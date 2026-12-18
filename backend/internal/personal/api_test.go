package personal_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/personal"
	"hms/internal/tenant"
)

const app = tenant.Prefix

type body = apitest.Body

var ctx = context.Background()

func hospital(t *testing.T) (s *apitest.Server, id uuid.UUID, slug string) {
	t.Helper()
	s = apitest.New(t)
	slug = "m" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	return s, uuid.MustParse(s.AddHospital(slug, "Sun Hospital")), slug
}

func TestBell(t *testing.T) {
	s, id, slug := hospital(t)
	asha, ravi := s.Staff(slug), s.Staff(slug)
	low := personal.Notice{Kind: "low_stock", Params: map[string]string{"items": "3"}, Link: "/stock", Once: true}
	slip := personal.Notice{Kind: "payslip_ready", Params: map[string]string{"month": "June 2026"}, Link: "/me/payslips"}
	s.Mine.Ring(ctx, id, []uuid.UUID{asha.UserID}, low)
	s.Mine.Ring(ctx, id, []uuid.UUID{asha.UserID}, low)
	s.Ahead += time.Minute
	s.Mine.Ring(ctx, id, []uuid.UUID{asha.UserID, ravi.UserID, uuid.New()}, slip)
	if got := asha.Bells(); !slices.Equal(got, []string{"payslip_ready /me/payslips", "low_stock /stock"}) {
		t.Fatal(got)
	}
	if got := ravi.Bells(); len(got) != 1 {
		t.Fatal(got)
	}

	// Reading one, then all; nobody can read another person's.
	list := asha.Do("GET", app+"/me/notifications", nil).Want(t, 200, "").Body
	if list["unread"] != 2.0 || list["list"].([]any)[0].(map[string]any)["params"].(map[string]any)["month"] != "June 2026" {
		t.Fatal(list)
	}
	first := list["list"].([]any)[0].(map[string]any)["id"]
	ravi.Do("POST", app+"/me/notifications/read", body{"id": first}).Want(t, 204, "")
	if len(asha.Bells()) != 2 || len(ravi.Bells()) != 1 {
		t.Fatal("someone else's notice was marked")
	}
	asha.Do("POST", app+"/me/notifications/read", body{"id": first}).Want(t, 204, "")
	if got := asha.Bells(); !slices.Equal(got, []string{"low_stock /stock"}) {
		t.Fatal(got)
	}
	asha.Do("POST", app+"/me/notifications/read", body{"id": nil}).Want(t, 204, "")
	s.Mine.Ring(ctx, id, []uuid.UUID{asha.UserID}, low) // the old one is read, so this one counts
	if got := asha.Bells(); len(got) != 1 {
		t.Fatal(got)
	}
	asha.Do("POST", app+"/me/notifications/read", body{"id": "x"}).Want(t, 400, "bad_json")

	// Three months later the old ones are gone.
	s.Ahead += 91 * 24 * time.Hour
	s.Mine.Ring(ctx, id, []uuid.UUID{asha.UserID}, slip)
	var kept int
	if err := s.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM user_notifications WHERE user_id = $1", asha.UserID).Scan(&kept); err != nil || kept != 1 {
		t.Fatal(kept, err)
	}
}

func TestBellStaysInItsHospital(t *testing.T) {
	s, id, _ := hospital(t)
	slug := "m" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.AddHospital(slug, "Moon Hospital")
	other := s.Staff(slug)
	s.Mine.Ring(ctx, id, []uuid.UUID{other.UserID}, personal.Notice{Kind: "low_stock", Link: "/stock"})
	if got := other.Bells(); len(got) != 0 {
		t.Fatal(got)
	}
	s.Hospital(slug).Do("GET", app+"/me/notifications", nil).Want(t, http.StatusUnauthorized, "not_signed_in")
}

func TestPreferences(t *testing.T) {
	s, _, slug := hospital(t)
	asha, ravi := s.Staff(slug), s.Staff(slug)
	get := func(b *apitest.Browser) body { return b.Do("GET", app+"/me/preferences", nil).Want(t, 200, "").Body }
	if p := get(asha); p["lang"] != "en" || p["storage"] != "device" || p["toured"] != false || p["saved"] != false {
		t.Fatal(p)
	}
	drive := "https://drive.google.com/drive/folders/1AbCdEfGhIjK?usp=sharing"
	save := func(lang, storage, folder string) apitest.Reply {
		return asha.Do("PUT", app+"/me/preferences", body{"lang": lang, "storage": storage, "folder": folder, "toured": true})
	}
	save("bn", "gdrive", "  "+drive+" ").Want(t, 204, "")
	save("bn", "gdrive", drive).Want(t, 204, "")
	if p := get(asha); p["lang"] != "bn" || p["folder"] != drive || p["toured"] != true || p["saved"] != true {
		t.Fatal(p)
	}
	if p := get(ravi); p["lang"] != "en" || p["folder"] != "" {
		t.Fatal(p)
	}
	for _, ok := range [][2]string{{"onedrive", "https://1drv.ms/f/s!abc"}, {"onedrive", "https://sun-my.sharepoint.com/f/x"}, {"dropbox", "https://www.dropbox.com/home/HMS"}, {"gdrive", "https://drive.google.com/drive/u/0/folders/1AbCdEfGhIjK"}} {
		save("en", ok[0], ok[1]).Want(t, 204, "")
	}
	for _, bad := range [][4]string{{"fr", "device", "", "lang"}, {"en", "ftp", drive, "storage"}, {"en", "gdrive", "", "folder"}, {"en", "gdrive", "http://drive.google.com/drive/folders/1AbCdEfGhIjK", "folder"},
		{"en", "gdrive", "https://drive.google.com.evil.example/drive/folders/1AbCdEfGhIjK", "folder"}, {"en", "gdrive", "https://drive.google.com@evil.example/drive/folders/1AbCdEfGhIjK", "folder"},
		{"en", "dropbox", "javascript:alert(1)", "folder"}, {"en", "dropbox", drive, "folder"}, {"en", "dropbox", "https://dropbox.com/" + strings.Repeat("x", 500), "folder"}} {
		if f := save(bad[0], bad[1], bad[2]).Want(t, 422, "invalid_input").Field(bad[3]); f == "" {
			t.Error(bad)
		}
	}
	save("en", "device", drive).Want(t, 204, "")
	if p := get(asha); p["folder"] != "" {
		t.Fatal(p)
	}
}
