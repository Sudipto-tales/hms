package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/notify/notifydb"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func (s *Service) ConsoleRoutes(r *access.Router) {
	view, manage := access.Can(platformauth.PermView), access.Can(platformauth.PermChannels)
	r.Handle(http.MethodGet, "/channel-providers", view, s.handleProviders)
	r.Handle(http.MethodGet, "/tenants/{id}/channels", view, s.handleChannels)
	r.Handle(http.MethodPost, "/tenants/{id}/channels", manage.Again(), s.handleSaveChannel)
	r.Handle(http.MethodPut, "/tenants/{id}/channels/{cid}", manage.Again(), s.handleSaveChannel)
	r.Handle(http.MethodDelete, "/tenants/{id}/channels/{cid}", manage, s.handleRemoveChannel)
	r.Handle(http.MethodPost, "/tenants/{id}/channels/{cid}/test", manage, s.handleTest)
	r.Handle(http.MethodPut, "/tenants/{id}/routing", manage, s.handleRouting)
	r.Handle(http.MethodPost, "/tenants/{id}/templates", manage, s.handleSaveTemplate)
	r.Handle(http.MethodPut, "/tenants/{id}/templates/{tid}", manage, s.handleSaveTemplate)
	r.Handle(http.MethodDelete, "/tenants/{id}/templates/{tid}", manage, s.handleRemoveTemplate)
	r.Handle(http.MethodGet, "/tenants/{id}/messages", view, s.handleMessages)
	r.Handle(http.MethodPost, "/tenants/{id}/messages/sample", manage, s.handleSample)
}

// HospitalRoutes: the Tenant Admin sees the channels, without secrets, and can't change them (v1).
func (s *Service) HospitalRoutes(r *access.Router) {
	r.Handle(http.MethodGet, "/channels", access.SignedIn(), s.handleHospitalChannels)
}

var (
	errNoTenant   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This hospital doesn't exist."}
	errNoChannel  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This channel doesn't exist. Please reload the page."}
	errNoTemplate = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This template doesn't exist. Please reload the page."}
	errRouted     = &httpx.Error{Status: http.StatusConflict, Code: "in_use", Message: "Messages are routed to this channel. Change the routing first."}
	errLabel      = httpx.Invalid(validate.Fields{"label": "This channel already has a sender with this name."})
	errTplTaken   = httpx.Invalid(validate.Fields{"key": "This channel already has a template with this name."})
	errNoRouteAPI = &httpx.Error{Status: http.StatusConflict, Code: "no_route", Message: "No channel is set for this kind of message. Set the routing first."}
)

type provider struct {
	Key     string  `json:"key"`
	Channel string  `json:"channel"`
	Name    string  `json:"name"`
	Fields  []field `json:"fields"`
}

type field struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"` // text, number, email, sender, digits
	Required bool   `json:"required"`
	Secret   bool   `json:"secret,omitempty"`
	Hint     string `json:"hint,omitempty"`
}

func toProvider(p notifydb.ChannelProvider) (provider, error) {
	out := provider{Key: p.Key, Channel: p.Channel, Name: p.Name}
	return out, json.Unmarshal(p.Fields, &out.Fields)
}

func (s *Service) handleProviders(w http.ResponseWriter, r *http.Request) error {
	var out []provider
	err := s.DB.AsPlatform(r.Context(), func(tx pgx.Tx) error {
		rows, err := notifydb.New(tx).Providers(r.Context())
		for _, p := range rows {
			v, e := toProvider(p)
			out = append(out, v)
			err = errors.Join(err, e)
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"providers": out})
	return nil
}

// inTenant runs f for the hospital in the address, as the console: with the platform audit log in reach.
func (s *Service) inTenant(r *http.Request, f func(tx pgx.Tx, q *notifydb.Queries, id uuid.UUID) error) error {
	id, err := tenant.IDOf(r)
	if err != nil {
		return err
	}
	return s.DB.AsPlatform(r.Context(), func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1 AND status <> 'deleted')", id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNoTenant
		}
		return f(tx, notifydb.New(tx), id)
	})
}

func record(r *http.Request, tx pgx.Tx, tenantID uuid.UUID, action string, details map[string]string) error {
	p := platformauth.From(r.Context())
	return audit.Platform(r.Context(), tx, audit.Event{At: time.Now(), UserID: &p.User.ID, Action: "platform.tenant." + action,
		TargetType: "tenant", TargetID: tenantID.String(), Client: httpx.ClientOf(r), Details: details})
}

type channelItem struct {
	ID           string            `json:"id"`
	Channel      string            `json:"channel"`
	Provider     string            `json:"provider"`
	Label        string            `json:"label"`
	Settings     map[string]string `json:"settings"`
	Secrets      map[string]string `json:"secrets"` // only the last characters
	Status       string            `json:"status"`
	LastTestedAt *time.Time        `json:"lastTestedAt"`
	LastError    string            `json:"lastError"`
}

func toChannel(c notifydb.TenantChannel) (channelItem, error) {
	out := channelItem{ID: c.ID.String(), Channel: c.Channel, Provider: c.Provider, Label: c.Label, Status: c.Status, LastTestedAt: c.LastTestedAt, LastError: c.LastError}
	return out, errors.Join(json.Unmarshal(c.Settings, &out.Settings), json.Unmarshal(c.Hints, &out.Secrets))
}

type routeItem struct {
	Purpose  string `json:"purpose"`
	Primary  string `json:"primary"`
	Fallback string `json:"fallback"`
}

type templateItem struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Channel  string `json:"channel"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Ref      string `json:"ref"`
	Language string `json:"language"`
	Approved bool   `json:"approved"`
}

func toTemplate(t notifydb.NotificationTemplate) templateItem {
	return templateItem{t.ID.String(), t.Key, t.Channel, t.Subject, t.Body, t.Ref, t.Language, t.Approved}
}

type setup struct {
	Channels  []channelItem  `json:"channels"`
	Routes    []routeItem    `json:"routes"`
	Templates []templateItem `json:"templates"`
}

func load(ctx context.Context, q *notifydb.Queries, id uuid.UUID) (setup, error) {
	out := setup{Channels: []channelItem{}, Routes: []routeItem{}, Templates: []templateItem{}}
	chans, err := q.Channels(ctx, id)
	if err != nil {
		return out, err
	}
	for _, c := range chans {
		item, err := toChannel(c)
		if err != nil {
			return out, err
		}
		out.Channels = append(out.Channels, item)
	}
	routes, err := q.Routes(ctx, id)
	if err != nil {
		return out, err
	}
	for _, r := range routes {
		item := routeItem{Purpose: r.Purpose, Primary: r.PrimaryID.String()}
		if r.FallbackID != nil {
			item.Fallback = r.FallbackID.String()
		}
		out.Routes = append(out.Routes, item)
	}
	tpls, err := q.Templates(ctx, id)
	for _, t := range tpls {
		out.Templates = append(out.Templates, toTemplate(t))
	}
	return out, err
}

func (s *Service) handleChannels(w http.ResponseWriter, r *http.Request) error {
	var out setup
	err := s.inTenant(r, func(_ pgx.Tx, q *notifydb.Queries, id uuid.UUID) (err error) {
		out, err = load(r.Context(), q, id)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleHospitalChannels(w http.ResponseWriter, r *http.Request) error {
	var out setup
	err := s.DB.InTenant(r.Context(), tenant.From(r.Context()).ID, func(tx pgx.Tx) (err error) {
		out, err = load(r.Context(), notifydb.New(tx), tenant.From(r.Context()).ID)
		return err
	})
	if err != nil {
		return err
	}
	for i := range out.Channels {
		out.Channels[i].Settings, out.Channels[i].Secrets = map[string]string{}, map[string]string{}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"channels": out.Channels, "routes": out.Routes})
	return nil
}

type channelBody struct {
	Channel  string            `json:"channel"`
	Provider string            `json:"provider"`
	Label    string            `json:"label"`
	Fields   map[string]string `json:"fields"`
}

func (b *channelBody) Validate(f validate.Fields) {
	f.Text("provider", &b.Provider, 40)
	f.Text("label", &b.Label, 40)
	if b.Fields == nil {
		b.Fields = map[string]string{}
	}
}

var (
	sender = regexp.MustCompile(`^[A-Z]{6}$`)
	digits = regexp.MustCompile(`^[0-9]{5,25}$`)
)

// check fits the typed fields to the provider's form. A blank secret keeps the saved one (old may be nil).
func (p provider) check(f validate.Fields, in map[string]string, old map[string]string) (plain, secret map[string]string) {
	plain, secret = map[string]string{}, map[string]string{}
	known := map[string]bool{}
	for _, d := range p.Fields {
		known[d.Key] = true
		v := in[d.Key]
		if d.Secret {
			switch {
			case v == "" && old != nil && old[d.Key] != "":
				v = old[d.Key]
			case v == "" && !d.Required:
			default:
				f.Secret(d.Key, v, 1000)
			}
			if v != "" {
				secret[d.Key] = v
			}
			continue
		}
		if v = strings.TrimSpace(v); v == "" {
			if d.Required {
				f.Add(d.Key, "This is required.")
			}
			continue
		}
		switch d.Type {
		case "number":
			if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 65535 {
				f.Add(d.Key, "Enter a port from 1 to 65535.")
			}
		case "email":
			f.Email(d.Key, &v)
		case "sender":
			if v = strings.ToUpper(v); !sender.MatchString(v) {
				f.Add(d.Key, "Six capital letters, as registered on DLT.")
			}
		case "digits":
			if !digits.MatchString(v) {
				f.Add(d.Key, "Digits only, as shown by the provider.")
			}
		default:
			f.Text(d.Key, &v, 200)
		}
		plain[d.Key] = v
	}
	for k := range in {
		if !known[k] {
			f.Add(k, "This provider has no such field.")
		}
	}
	return plain, secret
}

func hints(secret map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range secret {
		out[k] = "••••"
		if len(v) >= 8 {
			out[k] += v[len(v)-4:]
		}
	}
	return out
}

func (s *Service) handleSaveChannel(w http.ResponseWriter, r *http.Request) error {
	var b channelBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	editing := r.Method == http.MethodPut
	var saved channelItem
	err := s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		var old *notifydb.TenantChannel
		if editing {
			cid, err := uuid.Parse(chi.URLParam(r, "cid"))
			if err != nil {
				return errNoChannel
			}
			c, err := q.Channel(r.Context(), notifydb.ChannelParams{TenantID: tid, ID: cid})
			if errors.Is(err, pgx.ErrNoRows) {
				return errNoChannel
			}
			if err != nil {
				return err
			}
			old = &c
		}
		row, err := q.Provider(r.Context(), b.Provider)
		f := validate.Fields{}
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			f.Add("provider", "Choose one of the listed providers.")
		case err != nil:
			return err
		case old != nil && old.Channel != row.Channel:
			f.Add("provider", "Choose a provider for the same channel.")
		case old == nil && b.Channel != row.Channel:
			f.Add("channel", "This provider is for another channel.")
		}
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		p, err := toProvider(row)
		if err != nil {
			return err
		}
		var kept map[string]string
		if old != nil && old.Provider == b.Provider {
			all, err := s.settings(*old)
			if err != nil {
				return err
			}
			kept = all
		}
		plain, secret := p.check(f, b.Fields, kept)
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		id := uuid.New()
		if old != nil {
			id = old.ID
			taken, err := q.LabelTaken(r.Context(), notifydb.LabelTakenParams{TenantID: tid, Channel: old.Channel, Label: b.Label, ID: id})
			if err != nil {
				return err
			}
			if taken {
				return errLabel
			}
		}
		js, _ := json.Marshal(secret)
		sealed, keyID, err := s.Box.Seal(js, id.String())
		if err != nil {
			return err
		}
		ps, _ := json.Marshal(plain)
		hs, _ := json.Marshal(hints(secret))
		var c notifydb.TenantChannel
		if old == nil {
			c, err = q.AddChannel(r.Context(), notifydb.AddChannelParams{ID: id, TenantID: tid, Channel: row.Channel, Provider: row.Key, Label: b.Label, Settings: ps, Secrets: sealed, KeyID: keyID, Hints: hs})
			if errors.Is(err, pgx.ErrNoRows) {
				return errLabel
			}
		} else {
			c, err = q.ChangeChannel(r.Context(), notifydb.ChangeChannelParams{TenantID: tid, ID: id, Label: b.Label, Settings: ps, Secrets: sealed, KeyID: keyID, Hints: hs})
		}
		if err != nil {
			return err
		}
		if saved, err = toChannel(c); err != nil {
			return err
		}
		action := map[bool]string{false: "channel_added", true: "channel_changed"}[editing]
		// Never the values: which fields changed is enough.
		return record(r, tx, tid, action, map[string]string{"channel": c.Channel, "provider": p.Name, "label": c.Label})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, map[bool]int{false: http.StatusCreated, true: http.StatusOK}[editing], map[string]any{"channel": saved})
	return nil
}

func (s *Service) handleRemoveChannel(w http.ResponseWriter, r *http.Request) error {
	err := s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		cid, err := uuid.Parse(chi.URLParam(r, "cid"))
		if err != nil {
			return errNoChannel
		}
		c, err := q.Channel(r.Context(), notifydb.ChannelParams{TenantID: tid, ID: cid})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoChannel
		}
		if err != nil {
			return err
		}
		routed, err := q.ChannelRouted(r.Context(), notifydb.ChannelRoutedParams{TenantID: tid, Column2: cid})
		if err != nil {
			return err
		}
		if routed {
			return errRouted
		}
		if _, err := q.RemoveChannel(r.Context(), notifydb.RemoveChannelParams{TenantID: tid, ID: cid}); err != nil {
			return err
		}
		return record(r, tx, tid, "channel_removed", map[string]string{"channel": c.Channel, "label": c.Label})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type testBody struct {
	To       string `json:"to"`
	Template string `json:"template"` // SMS and WhatsApp send only approved texts
	Language string `json:"language"`
}

var language = regexp.MustCompile(`^[a-z]{2}(_[A-Z]{2})?$`)

func (b *testBody) Validate(f validate.Fields) {
	if b.Template != "" {
		f.Text("template", &b.Template, 100)
	}
	if b.Language == "" {
		b.Language = "en"
	}
	if !language.MatchString(b.Language) {
		f.Add("language", "A language code such as en or en_US.")
	}
}

func (s *Service) handleTest(w http.ResponseWriter, r *http.Request) error {
	var b testBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var ch notifydb.TenantChannel
	err := s.inTenant(r, func(_ pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		cid, err := uuid.Parse(chi.URLParam(r, "cid"))
		if err != nil {
			return errNoChannel
		}
		ch, err = q.Channel(r.Context(), notifydb.ChannelParams{TenantID: tid, ID: cid})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoChannel
		}
		return err
	})
	if err != nil {
		return err
	}
	f := validate.Fields{}
	if ch.Channel == "email" {
		f.Email("to", &b.To)
	} else {
		f.Phone("to", &b.To)
		if b.Template == "" {
			f.Add("template", "Give the name of a template approved at the provider.")
		}
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	// Outside the transaction: a slow provider must not hold it open.
	m := Outgoing{To: b.To, Subject: "Test message from HMS", Body: "This is a test of the " + ch.Label + " " + ch.Channel + " sender. It works.", Ref: b.Template, Language: b.Language}
	_, sendErr := s.send(r.Context(), ch, m)
	status, why := "verified", ""
	if sendErr != nil {
		status, why = "failing", sendErr.Error()
	}
	err = s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		if err := q.Tested(r.Context(), notifydb.TestedParams{Status: status, Error: why, TenantID: tid, ID: ch.ID}); err != nil {
			return err
		}
		return record(r, tx, tid, "channel_tested", map[string]string{"channel": ch.Channel, "label": ch.Label, "result": status})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"ok": sendErr == nil, "error": why})
	return nil
}

type routingBody struct {
	Routes []routeItem `json:"routes"`
}

func (b *routingBody) Validate(f validate.Fields) {
	seen := map[string]bool{}
	for i, r := range b.Routes {
		if !slices.Contains(Purposes, r.Purpose) || seen[r.Purpose] {
			f.Add("routes."+strconv.Itoa(i), "Each kind of message once, from the list.")
		}
		seen[r.Purpose] = true
	}
}

func (s *Service) handleRouting(w http.ResponseWriter, r *http.Request) error {
	var b routingBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		chans, err := q.Channels(r.Context(), tid)
		if err != nil {
			return err
		}
		ids := map[string]uuid.UUID{}
		for _, c := range chans {
			ids[c.ID.String()] = c.ID
		}
		f := validate.Fields{}
		otp := map[string]bool{}
		for _, rt := range b.Routes {
			if rt.Purpose == "otp" {
				otp[rt.Primary], otp[rt.Fallback] = true, rt.Fallback != ""
			}
		}
		if err := q.ClearRoutes(r.Context(), tid); err != nil {
			return err
		}
		for _, rt := range b.Routes {
			p, ok := ids[rt.Primary]
			if !ok {
				f.Add(rt.Purpose, "Choose one of this hospital's channels.")
				continue
			}
			var fb *uuid.UUID
			if rt.Fallback != "" {
				v, ok := ids[rt.Fallback]
				if !ok || v == p {
					f.Add(rt.Purpose, "The fallback must be another of this hospital's channels.")
					continue
				}
				fb = &v
			}
			// Promotions on the OTP sender get it throttled (Doc 07 §1).
			if rt.Purpose == "marketing" && (otp[rt.Primary] || (rt.Fallback != "" && otp[rt.Fallback])) {
				f.Add(rt.Purpose, "Marketing needs a sender of its own, not the one used for OTP.")
				continue
			}
			if err := q.AddRoute(r.Context(), notifydb.AddRouteParams{TenantID: tid, Purpose: rt.Purpose, PrimaryID: p, FallbackID: fb}); err != nil {
				return err
			}
		}
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		return record(r, tx, tid, "routing_changed", map[string]string{"purposes": strconv.Itoa(len(b.Routes))})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type templateBody struct {
	Key      string `json:"key"`
	Channel  string `json:"channel"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Ref      string `json:"ref"`
	Language string `json:"language"`
	Approved bool   `json:"approved"`
}

var templateKey = regexp.MustCompile(`^[a-z][a-z0-9_]{1,49}$`)

func (b *templateBody) Validate(f validate.Fields) {
	b.Key = strings.TrimSpace(b.Key)
	if !templateKey.MatchString(b.Key) {
		f.Add("key", "Lower-case letters, digits and _, such as appointment_booked.")
	}
	f.OneOf("channel", &b.Channel, "email", "sms", "whatsapp")
	if f.Note("body", &b.Body, 2000); b.Body == "" {
		f.Add("body", "This is required.")
	}
	if b.Channel == "email" {
		f.Text("subject", &b.Subject, 200)
		b.Ref = ""
		b.Approved = true
	} else {
		b.Subject = ""
		f.Text("ref", &b.Ref, 100)
	}
	if b.Language = strings.TrimSpace(b.Language); b.Language == "" {
		b.Language = "en"
	}
	if !language.MatchString(b.Language) {
		f.Add("language", "A language code such as en or en_US.")
	}
}

func (s *Service) handleSaveTemplate(w http.ResponseWriter, r *http.Request) error {
	var b templateBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	editing := r.Method == http.MethodPut
	var out templateItem
	err := s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		var t notifydb.NotificationTemplate
		var err error
		if editing {
			id, perr := uuid.Parse(chi.URLParam(r, "tid"))
			if perr != nil {
				return errNoTemplate
			}
			t, err = q.ChangeTemplate(r.Context(), notifydb.ChangeTemplateParams{TenantID: tid, ID: id, Subject: b.Subject, Body: b.Body, Ref: b.Ref, Language: b.Language, Approved: b.Approved})
			if errors.Is(err, pgx.ErrNoRows) {
				return errNoTemplate
			}
			if err == nil && (t.Key != b.Key || t.Channel != b.Channel) {
				return httpx.Invalid(validate.Fields{"key": "The name and channel can't change. Add a new template instead."})
			}
		} else {
			t, err = q.AddTemplate(r.Context(), notifydb.AddTemplateParams{TenantID: tid, Key: b.Key, Channel: b.Channel, Subject: b.Subject, Body: b.Body, Ref: b.Ref, Language: b.Language, Approved: b.Approved})
			if errors.Is(err, pgx.ErrNoRows) {
				return errTplTaken
			}
		}
		if err != nil {
			return err
		}
		out = toTemplate(t)
		return record(r, tx, tid, map[bool]string{false: "template_added", true: "template_changed"}[editing], map[string]string{"template": t.Key, "channel": t.Channel})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, map[bool]int{false: http.StatusCreated, true: http.StatusOK}[editing], map[string]any{"template": out})
	return nil
}

func (s *Service) handleRemoveTemplate(w http.ResponseWriter, r *http.Request) error {
	err := s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		id, err := uuid.Parse(chi.URLParam(r, "tid"))
		if err != nil {
			return errNoTemplate
		}
		t, err := q.RemoveTemplate(r.Context(), notifydb.RemoveTemplateParams{TenantID: tid, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoTemplate
		}
		if err != nil {
			return err
		}
		return record(r, tx, tid, "template_removed", map[string]string{"template": t.Key, "channel": t.Channel})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type messageItem struct {
	At       time.Time `json:"at"`
	Purpose  string    `json:"purpose"`
	Template string    `json:"template"`
	To       string    `json:"to"`
	Channel  string    `json:"channel"`
	Label    string    `json:"label"`
	Status   string    `json:"status"`
	Attempts int32     `json:"attempts"`
	Fallback bool      `json:"fallback"`
	Error    string    `json:"error"`
}

func (s *Service) handleMessages(w http.ResponseWriter, r *http.Request) error {
	out := []messageItem{}
	err := s.inTenant(r, func(_ pgx.Tx, q *notifydb.Queries, tid uuid.UUID) error {
		rows, err := q.Messages(r.Context(), tid)
		for _, m := range rows {
			out = append(out, messageItem{m.At, m.Purpose, m.Template, m.ShownTo, m.Channel, m.Label, m.Status, m.Attempts, m.OnFallback, m.Error})
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"messages": out})
	return nil
}

type sampleBody struct {
	Purpose  string `json:"purpose"`
	Template string `json:"template"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
}

func (b *sampleBody) Validate(f validate.Fields) {
	f.OneOf("purpose", &b.Purpose, Purposes...)
	if !templateKey.MatchString(b.Template) {
		f.Add("template", "Choose one of this hospital's templates.")
	}
	if b.Email == "" && b.Phone == "" {
		f.Add("email", "Give an email address or a mobile number.")
	}
	if b.Email != "" {
		f.Email("email", &b.Email)
	}
	if b.Phone != "" {
		f.Phone("phone", &b.Phone)
	}
}

// handleSample sends a made-up message of one kind through the real path: queue, routing, retries, fallback.
func (s *Service) handleSample(w http.ResponseWriter, r *http.Request) error {
	var b sampleBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	data := map[string]string{}
	var tid uuid.UUID
	err := s.inTenant(r, func(tx pgx.Tx, q *notifydb.Queries, id uuid.UUID) error {
		tid = id
		tpls, err := q.Templates(r.Context(), id)
		found := false
		for _, t := range tpls {
			if t.Key == b.Template {
				found = true
				for _, m := range variable.FindAllStringSubmatch(t.Subject+" "+t.Body, -1) {
					data[m[1]] = "Test"
				}
			}
		}
		if err == nil && !found {
			return httpx.Invalid(validate.Fields{"template": "Choose one of this hospital's templates."})
		}
		if err != nil {
			return err
		}
		return record(r, tx, id, "sample_sent", map[string]string{"purpose": b.Purpose, "template": b.Template})
	})
	if err != nil {
		return err
	}
	// Staff send it to themselves, so a marketing sample needs no patient's consent.
	id, err := s.Send(r.Context(), tid, Message{Purpose: b.Purpose, Template: b.Template, Email: b.Email, Phone: b.Phone, Data: data, Consent: true})
	if errors.Is(err, ErrNoRoute) {
		return errNoRouteAPI
	}
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusAccepted, map[string]any{"id": id})
	return nil
}
