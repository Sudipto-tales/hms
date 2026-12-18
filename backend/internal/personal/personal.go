// Package personal is what belongs to one signed-in person (step 24c): the bell, and their own
// choices of language, download folder and tour. Other modules ring the bell through Bell.
package personal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/live"
	"hms/internal/personal/personaldb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const keepDays = 90

// Notice is one line in the bell. Params hold numbers, dates and counts, never a patient's name.
type Notice struct {
	Kind   string
	Params map[string]string
	Link   string
	Once   bool // skip people who still have this one unread
}

// Bell is how other modules ring it, after their own change is saved.
type Bell func(ctx context.Context, t uuid.UUID, users []uuid.UUID, n Notice)

// Ring does nothing for a module opened without a bell, as in some tests.
func (b Bell) Ring(ctx context.Context, t uuid.UUID, users []uuid.UUID, n Notice) {
	if b != nil && len(users) > 0 {
		b(ctx, t, users, n)
	}
}

type Service struct {
	DB        *db.DB
	Redis     *redis.Client
	Now       func() time.Time
	StreamFor time.Duration
}

func Open(data *db.DB, rdb *redis.Client) *Service {
	return &Service{DB: data, Redis: rdb, Now: time.Now, StreamFor: 25 * time.Second}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	own := access.SignedIn().Own()
	r.Handle(http.MethodGet, "/me/notifications", own, s.handleList)
	r.Handle(http.MethodGet, "/me/notifications/stream", own, s.handleStream)
	r.Handle(http.MethodPost, "/me/notifications/read", own, s.handleRead)
	r.Handle(http.MethodGet, "/me/preferences", own, s.handlePrefs)
	r.Handle(http.MethodPut, "/me/preferences", own, s.handleSavePrefs)
}

func topic(t, user uuid.UUID) string { return live.Topic("bell", t, user) }

// Ring adds the notice for each person and tells their open screens. The work it reports is already
// saved, so a failure here is logged, not returned.
func (s *Service) Ring(ctx context.Context, t uuid.UUID, users []uuid.UUID, n Notice) {
	ctx = context.WithoutCancel(ctx)
	params, err := json.Marshal(n.Params)
	if err != nil || n.Params == nil {
		params = []byte("{}")
	}
	var told []uuid.UUID
	err = s.DB.InTenant(ctx, t, func(tx pgx.Tx) error {
		q := personaldb.New(tx)
		if err := q.DropOld(ctx, personaldb.DropOldParams{Users: users, Before: s.Now().AddDate(0, 0, -keepDays)}); err != nil {
			return err
		}
		told, err = q.Add(ctx, personaldb.AddParams{Kind: n.Kind, Params: params, Link: n.Link, At: s.Now(), Users: users, Once: n.Once})
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "bell not rung", "kind", n.Kind, "err", err)
		return
	}
	for _, u := range told {
		live.Publish(ctx, s.Redis, topic(t, u))
	}
}

func (s *Service) in(ctx context.Context, f func(q *personaldb.Queries, me uuid.UUID) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(personaldb.New(tx), hospitalauth.From(ctx).User.ID) })
}

type line struct {
	ID     uuid.UUID       `json:"id"`
	Kind   string          `json:"kind"`
	Params json.RawMessage `json:"params"`
	Link   string          `json:"link"`
	At     time.Time       `json:"at"`
	Read   bool            `json:"read"`
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	out, unread := []line{}, int64(0)
	err := s.in(r.Context(), func(q *personaldb.Queries, me uuid.UUID) error {
		rows, err := q.Latest(r.Context(), me)
		if err != nil {
			return fmt.Errorf("notifications: %w", err)
		}
		for _, n := range rows {
			out = append(out, line{n.ID, n.Kind, n.Params, n.Link, n.CreatedAt, n.ReadAt != nil})
		}
		unread, err = q.Unread(r.Context(), me)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"list": out, "unread": unread})
	return nil
}

func (s *Service) handleStream(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return live.Stream(w, r, s.Redis, topic(tenant.From(ctx).ID, hospitalauth.From(ctx).User.ID), s.StreamFor)
}

type readBody struct {
	ID *uuid.UUID `json:"id"` // nil: all of them
}

func (b *readBody) Validate(validate.Fields) {}

func (s *Service) handleRead(w http.ResponseWriter, r *http.Request) error {
	var b readBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx := r.Context()
	err := s.in(ctx, func(q *personaldb.Queries, me uuid.UUID) error {
		now := s.Now()
		return q.MarkRead(ctx, personaldb.MarkReadParams{UserID: me, At: &now, ID: b.ID})
	})
	if err != nil {
		return err
	}
	live.Publish(ctx, s.Redis, topic(tenant.From(ctx).ID, hospitalauth.From(ctx).User.ID))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type prefs struct {
	Lang    string `json:"lang"`
	Storage string `json:"storage"`
	Folder  string `json:"folder"`
	Toured  bool   `json:"toured"`
}

var folders = map[string]struct{ host, path *regexp.Regexp }{
	"gdrive":   {regexp.MustCompile(`^drive\.google\.com$`), regexp.MustCompile(`^/drive/(u/\d+/)?folders/[\w-]{10,}$`)},
	"onedrive": {regexp.MustCompile(`^((www\.)?onedrive\.live\.com|1drv\.ms|[a-z0-9-]+\.sharepoint\.com)$`), regexp.MustCompile(`^/.+`)},
	"dropbox":  {regexp.MustCompile(`^(www\.)?dropbox\.com$`), regexp.MustCompile(`^/.+`)},
}

func (b *prefs) Validate(f validate.Fields) {
	f.OneOf("lang", &b.Lang, "en", "hi", "bn")
	f.OneOf("storage", &b.Storage, "device", "gdrive", "onedrive", "dropbox")
	b.Folder = strings.TrimSpace(b.Folder)
	if b.Storage == "device" {
		b.Folder = ""
		return
	}
	rule, ok := folders[b.Storage]
	if !ok {
		return
	}
	u, err := url.Parse(b.Folder)
	if err != nil || len(b.Folder) > 500 || u.Scheme != "https" || u.User != nil || u.Port() != "" || !rule.host.MatchString(u.Hostname()) || !rule.path.MatchString(u.Path) {
		f.Add("folder", "Paste the link of a folder there, starting with https://.")
	}
}

func (s *Service) handlePrefs(w http.ResponseWriter, r *http.Request) error {
	out := prefs{Lang: "en", Storage: "device"}
	saved := false
	err := s.in(r.Context(), func(q *personaldb.Queries, me uuid.UUID) error {
		p, err := q.Prefs(r.Context(), me)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("preferences: %w", err)
		}
		out, saved = prefs{p.Lang, p.Storage, p.Folder, p.Toured}, true
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"lang": out.Lang, "storage": out.Storage, "folder": out.Folder, "toured": out.Toured, "saved": saved})
	return nil
}

func (s *Service) handleSavePrefs(w http.ResponseWriter, r *http.Request) error {
	var b prefs
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(r.Context(), func(q *personaldb.Queries, me uuid.UUID) error {
		return q.SavePrefs(r.Context(), personaldb.SavePrefsParams{UserID: me, Lang: b.Lang, Storage: b.Storage, Folder: b.Folder, Toured: b.Toured})
	})
	if err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
