package tenant_test

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
)

func picture(t *testing.T, w, h int, kind string) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, w, h))
	var err error
	switch kind {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "gif":
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fetch opens a file link the way a browser does: no sign-in.
func fetch(t *testing.T, url string) (int, string, []byte) {
	t.Helper()
	r, err := http.Get(url) //nolint:gosec // the test opens the links the API gave out
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return r.StatusCode, r.Header.Get("Content-Type"), data
}

func theme(r apitest.Reply) map[string]any { m, _ := r.Body["theme"].(map[string]any); return m }

var look = body{"displayName": "Star Care", "primary": "#4f46e5", "accent": "#ec4899"}

func TestTheme(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h, other := create(t, owner), create(t, owner)
	page := s.Hospital(h.slug)
	page.Do("GET", pub, nil).Want(t, 200, "") // cached without a theme

	owner.Do("PUT", h.path()+"/theme", look).Want(t, 200, "")
	if th := theme(page.Do("GET", pub, nil)); th["primary"] != "#4f46e5" || th["displayName"] != "Star Care" || th["logoUrl"] != "" {
		t.Fatal(th)
	}

	logo := picture(t, 40, 20, "png")
	for kind, data := range map[string]apitest.Upload{"logo": logo, "favicon": picture(t, 32, 32, "png"), "background": picture(t, 300, 200, "jpeg")} {
		owner.Do("PUT", h.path()+"/theme/"+kind, data).Want(t, 200, "")
	}
	th := theme(page.Do("GET", pub, nil))
	for _, name := range []string{"logoUrl", "faviconUrl", "backgroundUrl"} {
		if u, _ := th[name].(string); !strings.Contains(u, "/tenant/"+h.id+"/theme/") || !strings.Contains(u, "X-Amz-Signature") {
			t.Error(name, u)
		}
	}
	link := th["logoUrl"].(string)
	if code, kind, data := fetch(t, link); code != 200 || kind != "image/png" || !bytes.Equal(data, logo) {
		t.Fatal(code, kind, len(data))
	}
	// The page asks every few seconds: the same link, or it would load the picture each time.
	if again := theme(page.Do("GET", pub, nil))["logoUrl"]; again != link {
		t.Error("the link changed")
	}
	// Without the signature, and changed to another hospital's file, the storage refuses.
	plain, _, _ := strings.Cut(link, "?")
	for _, u := range []string{plain, strings.Replace(link, h.id, other.id, 1)} {
		if code, _, _ := fetch(t, u); code == 200 {
			t.Error("opens without permission:", u)
		}
	}
	if th := theme(s.Hospital(other.slug).Do("GET", pub, nil)); th != nil {
		t.Error("another hospital's theme:", th)
	}

	// Colors keep the pictures; a new logo replaces the old file; it can be taken away.
	owner.Do("PUT", h.path()+"/theme", look).Want(t, 200, "")
	owner.Do("PUT", h.path()+"/theme/logo", picture(t, 10, 10, "png")).Want(t, 200, "")
	if code, _, _ := fetch(t, link); code != 404 {
		t.Error("the old logo is still stored:", code)
	}
	if n := count(t, s, "SELECT count(*) FROM files WHERE tenant_id = $1", h.id); n != 3 {
		t.Error(n, "files")
	}
	if u := theme(owner.Do("DELETE", h.path()+"/theme/logo", nil).Want(t, 200, ""))["logoUrl"]; u != "" {
		t.Error(u)
	}
	owner.Do("DELETE", h.path()+"/theme/logo", nil).Want(t, 200, "") // twice is fine
	if n := count(t, s, "SELECT count(*) FROM files WHERE tenant_id = $1", h.id); n != 2 {
		t.Error(n, "files")
	}
	if audited(t, s, h.id, "theme_changed") != 2 || audited(t, s, h.id, "logo_changed") != 2 {
		t.Error("audit")
	}
}

func TestBadThemes(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h := create(t, owner)
	for field, values := range map[string][]any{
		"displayName": {"", strings.Repeat("a", 101), "a\nb", nil, 5},
		"primary":     {"", "red", "#FFFFFF", "#f59e0b", "#0d9488", "#0369a1}", nil, 5},
		"accent":      {"", "#12", "javascript:", nil},
		"logo_key":    {"tenant/x/y.png"},
	} {
		for _, v := range values {
			b := body{"displayName": "X", "primary": "#4f46e5", "accent": "#ec4899", field: v}
			if r := owner.Do("PUT", h.path()+"/theme", b); r.Code != 422 || r.Field(field) == "" {
				t.Errorf("%s=%v: %d %s", field, v, r.Code, r.Raw)
			}
		}
	}
	good := picture(t, 10, 10, "png")
	for name, data := range map[string]apitest.Upload{"empty": {}, "gif": picture(t, 5, 5, "gif"), "html": []byte("<html><script>alert(1)</script>"),
		"svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "cut off": good[:len(good)-20], "too wide": picture(t, 4001, 1, "png")} {
		if r := owner.Do("PUT", h.path()+"/theme/logo", data); r.Code != 422 || r.Field("image") == "" {
			t.Errorf("%s: %d %s", name, r.Code, r.Raw)
		}
	}
	owner.Do("PUT", h.path()+"/theme/logo", append(good, make([]byte, 1<<20)...)).Want(t, 413, "too_large")
	owner.Do("PUT", h.path()+"/theme/other", good).Want(t, 404, "not_found")
	owner.Do("PUT", list+"/"+uuid.NewString()+"/theme/logo", good).Want(t, 404, "not_found")
	if n := count(t, s, "SELECT count(*) FROM files WHERE tenant_id = $1", h.id) + count(t, s, "SELECT count(*) FROM tenant_themes WHERE tenant_id = $1", h.id); n != 0 {
		t.Error(n, "saved")
	}
}

func TestNotesActivityAndSignOut(t *testing.T) {
	s := apitest.New(t)
	owner, viewer := s.As("owner"), s.As("viewer")
	h, other := create(t, owner), create(t, owner)
	s.As("support").Do("POST", h.path()+"/notes", body{"text": " Called Dr. Sen \nwill pay Monday "}).Want(t, 201, "")
	for _, v := range []any{"", "  ", strings.Repeat("a", 1001), "a\x00b", nil, 5} {
		if r := owner.Do("POST", h.path()+"/notes", body{"text": v}); r.Code != 422 || r.Field("text") == "" {
			t.Errorf("%v: %d %s", v, r.Code, r.Raw)
		}
	}
	notes := viewer.Do("GET", h.path()+"/notes", nil).Want(t, 200, "").Body["notes"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["text"] != "Called Dr. Sen \nwill pay Monday" || notes[0].(map[string]any)["by"] != "Test support" {
		t.Error(notes)
	}
	if n := viewer.Do("GET", other.path()+"/notes", nil).Body["notes"].([]any); len(n) != 0 {
		t.Error("another hospital's notes:", n)
	}

	admin := s.Admin(h.slug)
	admin.Do("GET", "/api/v1/app/auth/me", nil).Want(t, 200, "")
	stays := s.Admin(other.slug)
	s.As("owner").Stale().Do("POST", h.path()+"/sign-out", body{}).Want(t, 403, "reauth_required")
	owner.Do("POST", h.path()+"/sign-out", body{}).Want(t, 204, "")
	if r := admin.Do("GET", "/api/v1/app/auth/me", nil); r.Code != 401 {
		t.Error("still signed in:", r.Code)
	}
	stays.Do("GET", "/api/v1/app/auth/me", nil).Want(t, 200, "")

	acts := viewer.Do("GET", h.path()+"/activity", nil).Want(t, 200, "").Body["activity"].([]any)
	if len(acts) != 2 || acts[0].(map[string]any)["action"] != "platform.tenant.signed_out" || acts[0].(map[string]any)["by"] != "Test owner" {
		t.Error(acts)
	}
}

func TestDetailsCanBeEdited(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h := create(t, owner)
	edit := func(b body) apitest.Reply {
		b["name"], b["slug"] = "Sun", h.slug
		return owner.Do("PATCH", h.path(), b)
	}
	edit(body{"city": " Pune ", "state": "Maharashtra", "gstin": "27abcde1234f1z5", "address": "a\nb"}).Want(t, 200, "")
	edit(body{"city": "Mumbai"}).Want(t, 200, "") // the rest stays
	d := owner.Do("GET", h.path(), nil).Want(t, 200, "").Body["tenant"].(map[string]any)
	if d["city"] != "Mumbai" || d["state"] != "Maharashtra" || d["gstin"] != "27ABCDE1234F1Z5" || d["address"] != "a\nb" {
		t.Error(d)
	}
	edit(body{"city": " ", "state": "", "gstin": "", "address": ""}).Want(t, 200, "")
	if d := owner.Do("GET", h.path(), nil).Body["tenant"].(map[string]any); d["city"] != "" || d["state"] != "" || d["gstin"] != "" {
		t.Error(d)
	}
	for field, v := range map[string]any{"city": strings.Repeat("a", 101), "state": "Mordor", "gstin": "x", "address": strings.Repeat("a", 301)} {
		if r := edit(body{field: v}); r.Code != 422 || r.Field(field) == "" {
			t.Error(field, r.Code, r.Raw)
		}
	}
}

func TestRolesOnTheHospitalsPage(t *testing.T) {
	s := apitest.New(t)
	h := create(t, s.As("owner"))
	for _, role := range platformauth.Roles {
		b := s.As(role)
		for _, path := range []string{"", "/notes", "/activity", "/users"} {
			// Every role reads a hospital's page, Developer too (G5 and the demo's role matrix).
			if r := b.Do("GET", h.path()+path, nil); r.Code != 200 {
				t.Error(role, path, r.Code)
			}
		}
		if r := b.Do("POST", h.path()+"/notes", body{"text": "x"}); (r.Code == 201) != (role == "owner" || role == "support" || role == "finance") {
			t.Error(role, "note", r.Code)
		}
		if role == "owner" {
			continue
		}
		b.Do("PUT", h.path()+"/theme", look).Want(t, 403, "forbidden")
		b.Do("PUT", h.path()+"/theme/logo", picture(t, 5, 5, "png")).Want(t, 403, "forbidden")
		b.Do("DELETE", h.path()+"/theme/logo", nil).Want(t, 403, "forbidden")
		b.Do("POST", h.path()+"/sign-out", body{}).Want(t, 403, "forbidden")
	}
}
