// Package notify sends a hospital's messages through its own email, SMS and WhatsApp accounts (Doc 07).
// Other modules call Send and never learn which provider is behind a channel.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/notify/notifydb"
)

const (
	Task         = "notify:send"
	TaskMaintain = "notify:maintain"
	// Tries per channel: the first and 3 retries. Then the fallback gets as many.
	tries = 4
)

var Purposes = []string{"otp", "appointment", "report", "billing", "marketing", "alert"}

type Service struct {
	DB        *db.DB
	Box       *crypto.Box
	Providers *Providers
	Enqueue   func(ctx context.Context, j Job) error
}

func Open(data *db.DB, masterKeys string, p *Providers, enqueue func(context.Context, Job) error) (*Service, error) {
	box, err := crypto.New(masterKeys)
	if err != nil {
		return nil, err
	}
	return &Service{DB: data, Box: box, Providers: p, Enqueue: enqueue}, nil
}

// Job names one message; what it says stays in the database.
type Job struct {
	Tenant uuid.UUID `json:"tenant"`
	ID     uuid.UUID `json:"id"`
	At     time.Time `json:"at"`
}

func Queue(c *asynq.Client) func(context.Context, Job) error {
	return func(ctx context.Context, j Job) error {
		b, err := json.Marshal(j)
		if err != nil {
			return err
		}
		// Retries are counted in the log row; this is only an upper bound.
		_, err = c.EnqueueContext(ctx, asynq.NewTask(Task, b), asynq.MaxRetry(2*tries+1), asynq.Queue("critical"))
		return err
	}
}

// Message is what a module asks to send. Data fills the template's {{names}}.
type Message struct {
	Purpose  string
	Template string
	Email    string
	Phone    string // +91…
	Data     map[string]string
	// Consent says the recipient agreed to marketing. Until patients exist (13) nobody has.
	Consent bool
}

var (
	ErrNoRoute   = errors.New("notify: this hospital has no channel for this kind of message")
	ErrNoConsent = errors.New("notify: marketing needs the recipient's consent")
	ErrNoAddress = errors.New("notify: no email or phone number")
)

// Send queues a message and returns at once; the worker delivers it.
func (s *Service) Send(ctx context.Context, tenant uuid.UUID, m Message) (uuid.UUID, error) {
	if !slices.Contains(Purposes, m.Purpose) {
		return uuid.Nil, fmt.Errorf("notify: unknown purpose %q", m.Purpose)
	}
	if m.Purpose == "marketing" && !m.Consent {
		return uuid.Nil, ErrNoConsent
	}
	if m.Email == "" && m.Phone == "" {
		return uuid.Nil, ErrNoAddress
	}
	data, err := json.Marshal(m.Data)
	if err != nil {
		return uuid.Nil, err
	}
	var j Job
	err = s.DB.InTenant(ctx, tenant, func(tx pgx.Tx) error {
		q := notifydb.New(tx)
		if _, err := q.Route(ctx, notifydb.RouteParams{TenantID: tenant, Purpose: m.Purpose}); errors.Is(err, pgx.ErrNoRows) {
			return ErrNoRoute
		} else if err != nil {
			return err
		}
		row, err := q.Log(ctx, notifydb.LogParams{TenantID: tenant, Purpose: m.Purpose, Template: m.Template, Email: m.Email,
			Phone: m.Phone, ShownTo: masked(m.Email, m.Phone), Data: data})
		j = Job{tenant, row.ID, row.At}
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.Enqueue(ctx, j); err != nil {
		_ = s.DB.InTenant(ctx, tenant, func(tx pgx.Tx) error {
			return notifydb.New(tx).Finished(ctx, notifydb.FinishedParams{Status: "failed", Error: "The queue was down.", ID: j.ID, At: j.At})
		})
		return uuid.Nil, fmt.Errorf("notify: queue: %w", err)
	}
	return j.ID, nil
}

func masked(email, phone string) string {
	var shown []string
	if name, domain, ok := strings.Cut(email, "@"); ok {
		shown = append(shown, string([]rune(name)[:1])+"•••@"+domain)
	}
	if len(phone) > 4 {
		shown = append(shown, "••••••"+phone[len(phone)-4:])
	}
	return strings.Join(shown, " · ")
}

var errRetry = errors.New("notify: will try again")

// Handle is the worker's job. It is safe to run twice: a message that isn't queued any more is left alone.
func (s *Service) Handle(ctx context.Context, t *asynq.Task) error {
	var j Job
	if err := json.Unmarshal(t.Payload(), &j); err != nil {
		return fmt.Errorf("%w: %w", err, asynq.SkipRetry)
	}
	var again bool
	// The row stays locked while sending, so a second worker can't send it too.
	err := s.DB.InTenant(ctx, j.Tenant, func(tx pgx.Tx) error {
		q := notifydb.New(tx)
		l, err := q.Queued(ctx, notifydb.QueuedParams{ID: j.ID, At: j.At})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && l.Status != "queued") {
			return nil
		}
		if err != nil {
			return err
		}
		again, err = s.attempt(ctx, q, l)
		return err
	})
	if err != nil {
		return err
	}
	if again {
		return errRetry
	}
	return nil
}

// attempt sends once and says whether to try again later.
func (s *Service) attempt(ctx context.Context, q *notifydb.Queries, l notifydb.NotificationLog) (bool, error) {
	give := func(why string, ch *notifydb.TenantChannel) (bool, error) {
		p := notifydb.FinishedParams{Status: "failed", Error: why, Attempts: l.Attempts, ID: l.ID, At: l.At}
		if ch != nil {
			p.ChannelID, p.Provider = &ch.ID, ch.Provider
		}
		return false, q.Finished(ctx, p)
	}
	route, err := q.Route(ctx, notifydb.RouteParams{TenantID: l.TenantID, Purpose: l.Purpose})
	if errors.Is(err, pgx.ErrNoRows) {
		return give("No channel is set for this kind of message.", nil)
	}
	if err != nil {
		return false, err
	}
	id := route.PrimaryID
	if l.OnFallback {
		if route.FallbackID == nil {
			return give("The fallback channel was removed.", nil)
		}
		id = *route.FallbackID
	}
	ch, err := q.Channel(ctx, notifydb.ChannelParams{TenantID: l.TenantID, ID: id})
	if err != nil {
		return false, err
	}
	ref, sendErr := s.deliver(ctx, q, ch, l)
	if sendErr == nil {
		if err := q.Worked(ctx, notifydb.WorkedParams{TenantID: l.TenantID, ID: ch.ID}); err != nil {
			return false, err
		}
		return false, q.Finished(ctx, notifydb.FinishedParams{Status: "sent", ChannelID: &ch.ID, Provider: ch.Provider, ProviderRef: ref,
			Attempts: l.Attempts + 1, ID: l.ID, At: l.At})
	}
	why := sendErr.Error()
	var setup setupError
	if !errors.As(sendErr, &setup) {
		// A wrong template is this message's problem, not the channel's.
		if err := q.Failing(ctx, notifydb.FailingParams{TenantID: l.TenantID, ID: ch.ID, LastError: why}); err != nil {
			return false, err
		}
	}
	tried := notifydb.TriedParams{Attempts: l.Attempts + 1, OnFallback: l.OnFallback, Error: why, ChannelID: &ch.ID, Provider: ch.Provider, ID: l.ID, At: l.At}
	switch {
	case tried.Attempts < tries && !errors.As(sendErr, &setup):
	case !l.OnFallback && route.FallbackID != nil:
		tried.Attempts, tried.OnFallback = 0, true
	default:
		l.Attempts = tried.Attempts
		return give(why, &ch)
	}
	return true, q.Tried(ctx, tried)
}

// setupError is a problem no retry can fix: a missing template or address.
type setupError struct{ why string }

func (e setupError) Error() string { return e.why }

var variable = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]*)\s*\}\}`)

func (s *Service) deliver(ctx context.Context, q *notifydb.Queries, ch notifydb.TenantChannel, l notifydb.NotificationLog) (string, error) {
	tpl, err := q.Template(ctx, notifydb.TemplateParams{TenantID: l.TenantID, Key: l.Template, Channel: ch.Channel})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", setupError{fmt.Sprintf("There is no %s template %q.", ch.Channel, l.Template)}
	}
	if err != nil {
		return "", err
	}
	if ch.Channel != "email" && !tpl.Approved {
		return "", setupError{fmt.Sprintf("The %s template %q isn't approved yet.", ch.Channel, l.Template)}
	}
	to := l.Phone
	if ch.Channel == "email" {
		to = l.Email
	}
	if to == "" {
		return "", setupError{"There is no " + map[bool]string{true: "email address", false: "phone number"}[ch.Channel == "email"] + " for this channel."}
	}
	var data map[string]string
	if err := json.Unmarshal(l.Data, &data); err != nil {
		return "", err
	}
	m := Outgoing{To: to, Ref: tpl.Ref, Language: tpl.Language}
	m.Subject, _ = fill(tpl.Subject, data)
	if m.Body, m.Vars = fill(tpl.Body, data); m.Vars == nil {
		return "", setupError{"The message is missing some of its details."}
	}
	return s.send(ctx, ch, m)
}

// fill puts the data into the text. Vars is nil when something is missing.
func fill(text string, data map[string]string) (string, []Var) {
	vars := []Var{}
	missing := false
	out := variable.ReplaceAllStringFunc(text, func(m string) string {
		name := variable.FindStringSubmatch(m)[1]
		v, ok := data[name]
		missing = missing || !ok
		vars = append(vars, Var{name, v})
		return v
	})
	if missing {
		return out, nil
	}
	return out, vars
}

func (s *Service) send(ctx context.Context, ch notifydb.TenantChannel, m Outgoing) (string, error) {
	send, ok := s.Providers.adapter(ch.Provider)
	if !ok {
		return "", setupError{"This provider can't send yet."}
	}
	settings, err := s.settings(ch)
	if err != nil {
		return "", err
	}
	return send(ctx, settings, m)
}

// settings opens the sealed secrets and adds them to the plain fields.
func (s *Service) settings(ch notifydb.TenantChannel) (map[string]string, error) {
	all := map[string]string{}
	if err := json.Unmarshal(ch.Settings, &all); err != nil {
		return nil, err
	}
	plain, err := s.Box.Open(ch.Secrets, ch.KeyID, ch.ID.String())
	if err != nil {
		return nil, fmt.Errorf("open channel secrets: %w", err)
	}
	secret := map[string]string{}
	if err := json.Unmarshal(plain, &secret); err != nil {
		return nil, err
	}
	for k, v := range secret {
		all[k] = v
	}
	return all, nil
}

// Maintain is the nightly job: the next months' log partitions.
func (s *Service) Maintain(ctx context.Context, _ *asynq.Task) error {
	return s.DB.AsPlatform(ctx, func(tx pgx.Tx) error {
		_, err := notifydb.New(tx).Partitions(ctx)
		return err
	})
}

// CanText says whether a message of this kind can reach a phone: its channel, or the fallback, is
// SMS or WhatsApp with an approved template.
func (s *Service) CanText(ctx context.Context, tenant uuid.UUID, purpose, template string) (ok bool, err error) {
	err = s.DB.InTenant(ctx, tenant, func(tx pgx.Tx) error {
		q := notifydb.New(tx)
		route, err := q.Route(ctx, notifydb.RouteParams{TenantID: tenant, Purpose: purpose})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, id := range []*uuid.UUID{&route.PrimaryID, route.FallbackID} {
			if id == nil || ok {
				continue
			}
			ch, err := q.Channel(ctx, notifydb.ChannelParams{TenantID: tenant, ID: *id})
			if err != nil {
				return err
			}
			if ch.Channel == "email" {
				continue
			}
			tpl, err := q.Template(ctx, notifydb.TemplateParams{TenantID: tenant, Key: template, Channel: ch.Channel})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			ok = tpl.Approved
		}
		return nil
	})
	return ok, err
}
