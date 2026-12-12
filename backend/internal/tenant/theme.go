package tenant

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/files"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/tenant/tenantdb"
	"hms/internal/validate"
)

// Theme is how a hospital's pages look. Colors only: no CSS is ever stored. No Primary: HMS's own look.
type Theme struct {
	Name       string `json:"name"`
	Primary    string `json:"primary"`
	Accent     string `json:"accent"`
	Logo       string `json:"logo"` // these three are file keys
	Favicon    string `json:"favicon"`
	Background string `json:"background"`
}

func themeOf(r tenantdb.TenantTheme) Theme {
	key := func(k *string) string {
		if k == nil {
			return ""
		}
		return *k
	}
	return Theme{r.DisplayName, r.PrimaryColor, r.AccentColor, key(r.LogoKey), key(r.FaviconKey), key(r.BackgroundKey)}
}

var plain = Theme{Primary: "#0f766e", Accent: "#f59e0b"}

type themeItem struct {
	Name       string `json:"displayName"`
	Primary    string `json:"primary"`
	Accent     string `json:"accent"`
	Logo       string `json:"logoUrl"`
	Favicon    string `json:"faviconUrl"`
	Background string `json:"backgroundUrl"`
}

// show turns file keys into links. Nil for a hospital without a theme.
func (s *Service) show(ctx context.Context, th Theme) (*themeItem, error) {
	if th.Primary == "" {
		return nil, nil
	}
	i := &themeItem{Name: th.Name, Primary: th.Primary, Accent: th.Accent}
	for key, link := range map[*string]*string{&th.Logo: &i.Logo, &th.Favicon: &i.Favicon, &th.Background: &i.Background} {
		var err error
		if *link, err = s.files.Link(ctx, *key); err != nil {
			return nil, err
		}
	}
	return i, nil
}

func readTheme(ctx context.Context, q *tenantdb.Queries, id uuid.UUID) (Theme, error) {
	row, err := q.Theme(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Theme{}, nil
	}
	return themeOf(row), err
}

var color = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// Contrast is WCAG's, of white on a color like #0f766e.
func contrastWithWhite(c string) float64 {
	n, _ := strconv.ParseUint(c[1:], 16, 32)
	part := func(shift int) float64 {
		v := float64(n>>shift&255) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 1.05 / (0.2126*part(16) + 0.7152*part(8) + 0.0722*part(0) + 0.05)
}

// Look is the part of a theme that is typed in.
type Look struct {
	DisplayName string `json:"displayName"`
	Primary     string `json:"primary"`
	Accent      string `json:"accent"`
}

func (b *Look) Validate(f validate.Fields) {
	f.Text("displayName", &b.DisplayName, 100)
	for field, c := range map[string]string{"primary": b.Primary, "accent": b.Accent} {
		if !color.MatchString(c) {
			f.Add(field, "Choose a color.")
		}
	}
	if color.MatchString(b.Primary) && contrastWithWhite(b.Primary) < 4.5 {
		f.Add("primary", "White text can't be read on this color. Choose a darker one.")
	}
}

// SaveLook is safe to repeat. Pictures stay.
func (s *Service) SaveLook(ctx context.Context, t Tenant, b Look, c httpx.Client) error {
	a := actor{platformauth.From(ctx), c}
	err := s.tx(ctx, func(tx pgx.Tx, q *tenantdb.Queries) error {
		row, err := lock(ctx, q, t.ID)
		if err != nil {
			return err
		}
		if err := q.SaveTheme(ctx, tenantdb.SaveThemeParams{TenantID: t.ID, DisplayName: b.DisplayName, PrimaryColor: b.Primary,
			AccentColor: b.Accent, UpdatedBy: a.User.ID}); err != nil {
			return err
		}
		return record(ctx, tx, a, "theme_changed", row, map[string]string{"primary": b.Primary, "accent": b.Accent})
	})
	if err != nil {
		return err
	}
	return s.forget(context.WithoutCancel(ctx), t.Slug)
}

func (s *Service) handleLook(w http.ResponseWriter, r *http.Request) error {
	t, err := s.of(r)
	if err != nil {
		return err
	}
	var b Look
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.SaveLook(r.Context(), t, b, httpx.ClientOf(r)); err != nil {
		return err
	}
	return s.writeTheme(w, r, t.ID)
}

func (s *Service) writeTheme(w http.ResponseWriter, r *http.Request, id uuid.UUID) error {
	var th Theme
	err := s.tx(r.Context(), func(_ pgx.Tx, q *tenantdb.Queries) (err error) {
		th, err = readTheme(r.Context(), q, id)
		return err
	})
	if err != nil {
		return err
	}
	i, err := s.show(r.Context(), th)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"theme": i})
	return nil
}

// Largest upload of each picture.
var pictures = map[string]int64{"logo": 1 << 20, "favicon": 256 << 10, "background": 2 << 20}

func (s *Service) pictureOf(r *http.Request) (t Tenant, kind string, err error) {
	kind = chi.URLParam(r, "picture")
	if _, known := pictures[kind]; !known {
		return t, kind, &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such picture."}
	}
	t, err = s.of(r)
	return t, kind, err
}

// setPicture puts f in the place of the old picture; nil only takes the old one away.
func (s *Service) setPicture(ctx context.Context, a actor, t Tenant, kind string, f *files.File) (old string, err error) {
	err = s.tx(ctx, func(tx pgx.Tx, q *tenantdb.Queries) error {
		row, err := lock(ctx, q, t.ID)
		if err != nil {
			return err
		}
		if err := q.StartTheme(ctx, tenantdb.StartThemeParams{TenantID: t.ID, DisplayName: row.Name, PrimaryColor: plain.Primary,
			AccentColor: plain.Accent, UpdatedBy: a.User.ID}); err != nil {
			return err
		}
		th, err := q.LockTheme(ctx, t.ID)
		if err != nil {
			return err
		}
		place := map[string]**string{"logo": &th.LogoKey, "favicon": &th.FaviconKey, "background": &th.BackgroundKey}[kind]
		if *place != nil {
			old = **place
		}
		*place = nil
		action := kind + "_removed"
		if f != nil {
			*place, action = &f.Key, kind+"_changed"
			if err := files.Record(ctx, tx, t.ID, *f, a.User.ID); err != nil {
				return err
			}
		}
		if err := q.SetImages(ctx, tenantdb.SetImagesParams{TenantID: t.ID, LogoKey: th.LogoKey, FaviconKey: th.FaviconKey,
			BackgroundKey: th.BackgroundKey, UpdatedBy: a.User.ID}); err != nil {
			return err
		}
		if old != "" {
			if err := files.Drop(ctx, tx, t.ID, old); err != nil {
				return err
			}
		}
		return record(ctx, tx, a, action, row, map[string]string{})
	})
	return old, err
}

func (s *Service) handlePicture(w http.ResponseWriter, r *http.Request) error {
	t, kind, err := s.pictureOf(r)
	if err != nil {
		return err
	}
	var f *files.File
	if r.Method == http.MethodPut {
		data, mime, ext, err := files.Image(w, r, pictures[kind])
		if err != nil {
			return err
		}
		up, err := s.files.Put(r.Context(), t.ID, "theme", mime, ext, data)
		if err != nil {
			return err
		}
		f = &up
	}
	ctx := context.WithoutCancel(r.Context()) // hanging up must not leave the file half in use
	old, err := s.setPicture(ctx, actorOf(r), t, kind, f)
	if err != nil {
		if f != nil {
			s.files.Remove(ctx, f.Key)
		}
		return err
	}
	if err := s.forget(ctx, t.Slug); err != nil {
		return err
	}
	s.files.Remove(ctx, old)
	return s.writeTheme(w, r, t.ID)
}
