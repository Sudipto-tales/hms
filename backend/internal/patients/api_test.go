package patients_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/testenv"
)

const (
	app     = tenant.Prefix
	console = platformauth.Prefix
)

type body = apitest.Body

var ctx = context.Background()

type world struct {
	*apitest.Server
	t           *testing.T
	id, slug    string
	main, north string
	admin       *apitest.Browser
}

func newWorld(t *testing.T) *world { t.Helper(); return worldIn(t, apitest.New(t)) }

func worldIn(t *testing.T, s *apitest.Server) *world {
	t.Helper()
	w := &world{Server: s, t: t, slug: "p" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var plan string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'").Scan(&plan); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": plan}).Want(t, 204, "")
	for name, at := range map[string]*string{"Main": &w.main, "North": &w.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, name, name == "Main").Scan(at); err != nil {
			t.Fatal(err)
		}
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	return w
}

func (w *world) as(branch string, perms ...string) *apitest.Browser {
	w.t.Helper()
	b := w.Staff(w.slug)
	var role string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO roles (tenant_id, name) VALUES ($1, $2) RETURNING id::text", w.id, "R "+uuid.NewString()[:8]).Scan(&role); err != nil {
		w.t.Fatal(err)
	}
	for _, p := range perms {
		if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1, $2, $3)", w.id, role, p); err != nil {
			w.t.Fatal(err)
		}
	}
	var at any
	if branch != "" {
		at = branch
	}
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, at); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = branch
	if branch == "" {
		b.Branch = w.main
	}
	return b
}

func (w *world) audited(action string) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// person is a made-up registration; tests change what they need.
func person(name, phone string) body {
	return body{"key": uuid.NewString(), "name": name, "phone": phone, "dob": "1990-05-04", "sex": "M", "blood": "B+",
		"idType": "aadhaar", "idNumber": "2345 6789 0123", "address": "1 Test Street", "kinName": "Test Kin", "kinRelation": "Wife",
		"kinPhone": "9000000001", "allergies": "Penicillin", "chronic": "", "payer": "Star Health", "policy": "SH-1",
		"consent": body{"care": true, "share": true, "marketing": false}}
}

func with(b body, kv ...any) body {
	out := body{}
	for k, v := range b {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func list(t *testing.T, b *apitest.Browser, query string) []map[string]any {
	t.Helper()
	r := b.Do("GET", app+"/patients"+query, nil).Want(t, 200, "")
	var out []map[string]any
	for _, x := range r.Body["patients"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func names(ps []map[string]any) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p["name"].(string))
	}
	return out
}

func TestRegisterAndFind(t *testing.T) {
	w := newWorld(t)
	r := w.admin.Do("POST", app+"/patients", person("Test Patient Alpha", "98765 43210")).Want(t, 201, "")
	id, mrn := r.Body["id"].(string), r.Body["mrn"].(string)
	if want := strings.ToUpper(w.slug[:8]) + "-000001"; mrn != want {
		t.Fatalf("mrn %s, want %s", mrn, want)
	}
	w.admin.Do("POST", app+"/patients", with(person("Test Patient Beta", "9123456780"), "payer", "", "policy", "", "idType", "voter", "idNumber", "abc1234567")).Want(t, 201, "")

	for q, want := range map[string][]string{"?q=3210": {"Test Patient Alpha"}, "?q=beta": {"Test Patient Beta"}, "?q=" + strings.ToLower(mrn): {"Test Patient Alpha"},
		"?q=test+patient": {"Test Patient Beta", "Test Patient Alpha"}, "?q=%25": {}, "?q=a": {}, "?q=Alpha+%25": {"Test Patient Alpha"}, "?filter=insured": {"Test Patient Alpha"}, "?q=nobody": {}} {
		if got := names(list(t, w.admin, q)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	if c := w.admin.Do("GET", app+"/patients/counts", nil).Want(t, 200, "").Body; c["total"] != 2.0 || c["insured"] != 1.0 || c["noConsent"] != 0.0 || c["thisMonth"] != 2.0 {
		t.Fatal(c)
	}
	if p := list(t, w.admin, "?q=alpha")[0]; p["phone"] != "3210" || p["insurance"] != "Star Health" || p["consent"] != true || p["age"] == nil {
		t.Fatal(p)
	}

	got := w.admin.Do("GET", app+"/patients/"+id, nil).Want(t, 200, "").Body
	if got["phone"] != "+919876543210" || got["blood"] != "B+" || got["dob"] != "1990-05-04" || got["version"] != 1.0 {
		t.Fatal(got)
	}
	if pr := got["idProof"].(map[string]any); pr["kind"] != "aadhaar" || pr["last4"] != "0123" {
		t.Fatal(pr)
	}
	if k := got["kin"].(map[string]any); k["name"] != "Test Kin" || k["phone"] != "+919000000001" {
		t.Fatal(k)
	}
	if w.audited("patient.viewed") != 1 || w.audited("patient.registered") != 2 {
		t.Fatal("audit")
	}
	// Aadhaar: only the last four digits are kept anywhere; other IDs are sealed.
	var aadhaarSealed, voterSealed bool
	if err := w.Deps.DB.QueryRow(ctx, "SELECT bool_or(sealed IS NOT NULL) FILTER (WHERE kind = 'aadhaar'), bool_or(sealed IS NOT NULL AND position('ABC1234567' in encode(sealed, 'escape')) = 0) FILTER (WHERE kind = 'voter') FROM patient_identifiers WHERE tenant_id = $1", w.id).Scan(&aadhaarSealed, &voterSealed); err != nil {
		t.Fatal(err)
	}
	if aadhaarSealed || !voterSealed {
		t.Fatal("identifiers", aadhaarSealed, voterSealed)
	}
	var leak int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND (details::text LIKE '%Alpha%' OR details::text LIKE '%9876543210%' OR details::text LIKE '%Penicillin%')", w.id).Scan(&leak); err != nil || leak != 0 {
		t.Fatal("patient data in the audit log", leak, err)
	}

	// Same name, phone and birth date: warned; saved once confirmed.
	dup := w.admin.Do("POST", app+"/patients", with(person(" test  patient alpha ", "+91 98765 43210"))).Want(t, 409, "duplicate")
	if m := dup.Body["matches"].([]any); len(m) != 1 || m[0].(map[string]any)["mrn"] != mrn {
		t.Fatal(dup.Raw)
	}
	w.admin.Do("POST", app+"/patients", with(person("Test Patient Alpha", "9876543210"), "dob", "1991-01-01")).Want(t, 201, "")
	w.admin.Do("POST", app+"/patients", with(person("Test Patient Alpha", "9876543210"), "confirmDuplicate", true)).Want(t, 201, "")
	if m := w.admin.Do("GET", app+"/patients/duplicates?phone=9876543210", nil).Want(t, 200, "").Body["matches"].([]any); len(m) != 3 {
		t.Fatal(m)
	}
	if m := w.admin.Do("GET", app+"/patients/duplicates?phone=12", nil).Want(t, 200, "").Body["matches"].([]any); len(m) != 0 {
		t.Fatal(m)
	}

	// Edit: versioned, the ID kept when the number is left empty.
	edit := with(person("Test Patient Alpha Two", "9876543210"), "version", 1, "idNumber", "", "payer", "", "policy", "", "kinName", "", "kinRelation", "", "kinPhone", "")
	delete(edit, "key")
	delete(edit, "consent")
	w.admin.Do("PUT", app+"/patients/"+id, edit).Want(t, 200, "")
	w.admin.Do("PUT", app+"/patients/"+id, edit).Want(t, 409, "stale")
	got = w.admin.Do("GET", app+"/patients/"+id, nil).Want(t, 200, "").Body
	if got["name"] != "Test Patient Alpha Two" || got["version"] != 2.0 || got["kin"] != nil || got["insurance"] != nil || got["idProof"].(map[string]any)["last4"] != "0123" {
		t.Fatal(got)
	}
	w.admin.Do("PUT", app+"/patients/"+id, with(edit, "version", 2, "idType", "passport")).Want(t, 422, "invalid_input")

	// Withdrawing consent is recorded and shows in the list.
	w.admin.Do("DELETE", app+"/patients/"+id+"/consents/care", nil).Want(t, 200, "")
	w.admin.Do("DELETE", app+"/patients/"+id+"/consents/care", nil).Want(t, 200, "")
	if got := names(list(t, w.admin, "?filter=noconsent")); !slices.Equal(got, []string{"Test Patient Alpha Two"}) {
		t.Fatal(got)
	}
	w.admin.Do("POST", app+"/patients/"+id+"/consents/care", nil).Want(t, 200, "")
	w.admin.Do("POST", app+"/patients/"+id+"/consents/marketing", nil).Want(t, 200, "")
	w.admin.Do("POST", app+"/patients/"+id+"/consents/spam", nil).Want(t, 422, "invalid_input")
	if w.audited("patient.consent_withdrawn") != 1 || w.audited("patient.consent_given") != 2 || w.audited("patient.updated") != 1 {
		t.Fatal("consent audit")
	}
	cs := w.admin.Do("GET", app+"/patients/"+id, nil).Want(t, 200, "").Body["consents"].([]any)
	if len(cs) != 4 {
		t.Fatal(cs)
	}
}

func TestMRNsHaveNoGaps(t *testing.T) {
	w := newWorld(t)
	first := person("Test Repeat", "9000000100")
	w.admin.Do("POST", app+"/patients", first).Want(t, 201, "")
	var wg sync.WaitGroup
	codes := make([]int, 24)
	for i := range codes {
		wg.Go(func() {
			b := person(fmt.Sprintf("Test Many %d", i), fmt.Sprintf("90000002%02d", i))
			if i%4 == 0 {
				b = with(first, "key", uuid.NewString()) // a duplicate: refused after taking a number
			}
			codes[i] = w.admin.Do("POST", app+"/patients", b).Code
		})
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 201 {
			ok++
		} else if c != 409 {
			t.Fatal(codes)
		}
	}
	rows, err := w.Deps.DB.Query(ctx, "SELECT mrn FROM patients WHERE tenant_id = $1", w.id)
	if err != nil {
		t.Fatal(err)
	}
	var mrns []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		mrns = append(mrns, m)
	}
	sort.Strings(mrns)
	if len(mrns) != ok+1 || ok != 18 {
		t.Fatal(len(mrns), ok)
	}
	for i, m := range mrns {
		if !strings.HasSuffix(m, fmt.Sprintf("-%06d", i+1)) {
			t.Fatalf("gap at %d: %v", i, mrns)
		}
	}
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		name, field string
		b           body
	}{
		{"no name", "name", with(person("", "9876543210"))},
		{"long name", "name", with(person(strings.Repeat("a", 101), "9876543210"))},
		{"bad phone", "phone", with(person("Test A", "12345"))},
		{"landline", "phone", with(person("Test A", "0221234567"))},
		{"future dob", "dob", with(person("Test A", "9876543210"), "dob", "2999-01-01")},
		{"bad dob", "dob", with(person("Test A", "9876543210"), "dob", "04/05/1990")},
		{"sex", "sex", with(person("Test A", "9876543210"), "sex", "X")},
		{"blood", "blood", with(person("Test A", "9876543210"), "blood", "C+")},
		{"aadhaar short", "idNumber", with(person("Test A", "9876543210"), "idNumber", "1234")},
		{"aadhaar starts 1", "idNumber", with(person("Test A", "9876543210"), "idNumber", "123456789012")},
		{"abha", "idNumber", with(person("Test A", "9876543210"), "idType", "abha", "idNumber", "12-3")},
		{"id kind", "idType", with(person("Test A", "9876543210"), "idType", "pan")},
		{"number no kind", "idType", with(person("Test A", "9876543210"), "idType", "none")},
		{"kin phone", "kinPhone", with(person("Test A", "9876543210"), "kinPhone", "55")},
		{"kin no name", "kinName", with(person("Test A", "9876543210"), "kinName", "")},
		{"policy no payer", "payer", with(person("Test A", "9876543210"), "payer", "Self-pay")},
		{"no consent", "consent", with(person("Test A", "9876543210"), "consent", body{"care": false, "share": true})},
		{"consent missing", "consent", with(person("Test A", "9876543210"), "consent", nil)},
		{"no key", "key", with(person("Test A", "9876543210"), "key", "x")},
		{"address", "address", with(person("Test A", "9876543210"), "address", strings.Repeat("a", 301))},
		{"control chars", "name", with(person("Test\u0007A", "9876543210"))},
	} {
		t.Run(c.name, func(t *testing.T) {
			if r := w.admin.Do("POST", app+"/patients", c.b).Want(t, 422, "invalid_input"); r.Field(c.field) == "" {
				t.Fatal(r.Raw)
			}
		})
	}
	w.admin.Do("POST", app+"/patients", `{"name": 5}`).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/patients", with(person("Test A", "9876543210"), "extra", 1)).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/patients", body{"name": strings.Repeat("a", 70<<10)}).Want(t, 413, "too_large")
	w.admin.Do("GET", app+"/patients/nope", nil).Want(t, 404, "not_found")
	w.admin.Do("GET", app+"/patients/"+uuid.NewString(), nil).Want(t, 404, "not_found")
	edit := with(person("Test A", "9876543210"), "version", 1)
	w.admin.Do("PUT", app+"/patients/"+uuid.NewString(), edit).Want(t, 422, "invalid_input") // key and consent aren't edited
	if n := len(list(t, w.admin, "")); n != 0 {
		t.Fatal(n)
	}
}

func TestDoubleSubmit(t *testing.T) {
	w := newWorld(t)
	b := person("Test Twice", "9000000300")
	var wg sync.WaitGroup
	ids := make([]string, 4)
	for i := range ids {
		wg.Go(func() {
			r := w.admin.Do("POST", app+"/patients", b)
			if r.Code != 201 && r.Code != 200 {
				t.Error(r.Raw)
			}
			ids[i], _ = r.Body["id"].(string)
		})
	}
	wg.Wait()
	if one := slices.Compact(slices.Sorted(slices.Values(ids))); len(one) != 1 || one[0] == "" {
		t.Fatal(ids)
	}
	if n := len(list(t, w.admin, "")); n != 1 || w.audited("patient.registered") != 1 {
		t.Fatal(n)
	}
}

func TestRoles(t *testing.T) {
	w := newWorld(t)
	id := w.admin.Do("POST", app+"/patients", person("Test Roles", "9000000400")).Want(t, 201, "").Body["id"].(string)
	nobody := w.as(w.main, "doctor:read")
	nobody.Do("GET", app+"/patients", nil).Want(t, 403, "forbidden")
	nobody.Do("GET", app+"/patients/counts", nil).Want(t, 403, "forbidden")
	nobody.Do("GET", app+"/patients/"+id, nil).Want(t, 403, "forbidden")

	reader := w.as(w.main, "patient:read")
	if l := list(t, reader, ""); len(l) != 1 {
		t.Fatal(l)
	}
	got := reader.Do("GET", app+"/patients/"+id, nil).Want(t, 200, "").Body
	if got["phone"] != "•••• 0400" || got["kin"].(map[string]any)["phone"] != "•••• 0001" || got["canEdit"] != false {
		t.Fatal(got)
	}
	reader.Do("POST", app+"/patients", person("Test Other", "9000000401")).Want(t, 403, "forbidden")
	reader.Do("PUT", app+"/patients/"+id, body{}).Want(t, 403, "forbidden")
	reader.Do("DELETE", app+"/patients/"+id+"/consents/care", nil).Want(t, 403, "forbidden")
	reader.Do("GET", app+"/patients/duplicates?phone=9000000400", nil).Want(t, 403, "forbidden")

	// A front desk at North registers there; the record is shared by every branch.
	desk := w.as(w.north, "patient:read", "patient:create")
	nid := desk.Do("POST", app+"/patients", person("Test North", "9000000402")).Want(t, 201, "").Body["id"].(string)
	if p := reader.Do("GET", app+"/patients/"+nid, nil).Want(t, 200, "").Body; p["homeBranchId"] != w.north {
		t.Fatal(p)
	}
	desk.Branch = w.main
	desk.Do("POST", app+"/patients", person("Test Main", "9000000403")).Want(t, 403, "branch_forbidden")
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	other := worldIn(t, w.Server)
	id := w.admin.Do("POST", app+"/patients", person("Test Ours", "9000000500")).Want(t, 201, "").Body["id"].(string)
	other.admin.Do("GET", app+"/patients/"+id, nil).Want(t, 404, "not_found")
	other.admin.Do("PUT", app+"/patients/"+id, with(person("Test Theirs", "9000000500"), "version", 1, "key", "", "consent", nil)).Want(t, 404, "not_found")
	other.admin.Do("DELETE", app+"/patients/"+id+"/consents/care", nil).Want(t, 404, "not_found")
	if c := other.admin.Do("GET", app+"/patients/counts", nil).Want(t, 200, "").Body; c["total"] != 0.0 {
		t.Fatal(c)
	}
	if l := list(t, other.admin, "?q=0500"); len(l) != 0 {
		t.Fatal(l)
	}
	if m := other.admin.Do("GET", app+"/patients/duplicates?phone=9000000500", nil).Want(t, 200, "").Body["matches"].([]any); len(m) != 0 {
		t.Fatal(m)
	}
	// Each hospital counts its own MRNs.
	if mrn := other.admin.Do("POST", app+"/patients", person("Test Theirs", "9000000500")).Want(t, 201, "").Body["mrn"].(string); !strings.HasSuffix(mrn, "-000001") {
		t.Fatal(mrn)
	}
}

// Done when: search returns in under 200 ms with 200k patients.
func TestSearchSpeed(t *testing.T) {
	w := newWorld(t)
	t.Cleanup(func() {
		if _, err := w.Deps.DB.Exec(ctx, "DELETE FROM patients WHERE tenant_id = $1 AND mrn LIKE 'P-%'", w.id); err != nil {
			t.Error(err)
		}
	})
	_, err := w.Deps.DB.Exec(ctx, `INSERT INTO patients (tenant_id, mrn, name, sex, phone, home_branch_id, client_key, created_by)
		SELECT $1, 'P-' || lpad(i::text, 6, '0'), 'Test Person ' || md5(i::text), 'F', '+919' || lpad(i::text, 9, '0'), $2, gen_random_uuid(), $3
		FROM generate_series(1, 200000) i`, w.id, w.main, w.admin.UserID)
	if err != nil {
		t.Fatal(err)
	}
	// Without fresh statistics the foreign key check below may walk all of the hospital's patients for each term.
	if _, err := testenv.Owner(t).Exec(ctx, "ANALYZE patients"); err != nil {
		t.Fatal(err)
	}
	// The same terms the app stores (termsOf), built in SQL for speed.
	if _, err := w.Deps.DB.Exec(ctx, `INSERT INTO patient_search_terms (tenant_id, patient_id, term)
		SELECT DISTINCT tenant_id, id, t FROM patients, unnest(ARRAY['test', 'person', split_part(name, ' ', 3), right(phone, 10), right(phone, 4), lower(mrn), split_part(mrn, '-', 2)]) t
		WHERE tenant_id = $1 AND mrn LIKE 'P-%'`, w.id); err != nil {
		t.Fatal(err)
	}
	// Only the owner may ANALYZE (the admin role's would be skipped); in production autovacuum does it.
	if _, err := testenv.Owner(t).Exec(ctx, "ANALYZE patients, patient_search_terms"); err != nil {
		t.Fatal(err)
	}
	if r := w.admin.Do("GET", app+"/patients?q=t", nil).Want(t, 200, ""); r.Body["short"] != true || len(r.Body["patients"].([]any)) != 0 {
		t.Fatal(r.Raw)
	}
	for _, q := range []string{"9000123456", "c4ca4238", "p-104", "", "4567", "test person", "te"} {
		list(t, w.admin, "?q="+url.QueryEscape(q)) // warm
		start := time.Now()
		l := list(t, w.admin, "?q="+url.QueryEscape(q))
		took := time.Since(start)
		t.Logf("%q: %v", q, took)
		if took > 200*time.Millisecond {
			t.Errorf("%q took %v", q, took)
		}
		if len(l) == 0 {
			t.Errorf("%q: %d", q, len(l))
		}
	}
}

func TestHealthCard(t *testing.T) {
	w := newWorld(t)
	other := worldIn(t, w.Server)
	id := w.admin.Do("POST", app+"/patients", person("Test Card", "9000000600")).Want(t, 201, "").Body["id"].(string)
	token := w.admin.Do("GET", app+"/patients/"+id+"/card", nil).Want(t, 200, "").Body["token"].(string)
	if strings.Contains(token, id) || len(token) > 200 {
		t.Fatal(token)
	}
	reader := w.as(w.main, "patient:read")
	if got := reader.Do("GET", app+"/patients/by-card?t="+token, nil).Want(t, 200, "").Body["id"]; got != id {
		t.Fatal(got)
	}
	other.admin.Do("GET", app+"/patients/by-card?t="+token, nil).Want(t, 404, "not_found")
	other.admin.Do("GET", app+"/patients/"+id+"/card", nil).Want(t, 404, "not_found")
	for _, bad := range []string{"", "x", "k1.AAAA", token + "A", strings.Repeat("a", 300)} {
		w.admin.Do("GET", app+"/patients/by-card?t="+bad, nil).Want(t, 404, "not_found")
	}
	w.as(w.main, "doctor:read").Do("GET", app+"/patients/by-card?t="+token, nil).Want(t, 403, "forbidden")
}

func picture(t *testing.T) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFiles(t *testing.T) {
	w := newWorld(t)
	other := worldIn(t, w.Server)
	id := w.admin.Do("POST", app+"/patients", person("Test Files", "9000000700")).Want(t, 201, "").Body["id"].(string)
	base := app + "/patients/" + id + "/files"
	f := w.admin.Do("POST", base+"?name=Old+report%3Cb%3E.png", picture(t)).Want(t, 201, "").Body
	if f["name"] != "Old reportb.png" || f["type"] != "image/png" {
		t.Fatal(f)
	}
	fid := f["id"].(string)
	w.admin.Do("POST", base, apitest.Upload("%PDF-1.4\nhello\n%%EOF")).Want(t, 201, "")
	if r := w.admin.Do("POST", base, apitest.Upload("not a file")); r.Code != 422 || r.Field("file") == "" {
		t.Fatal(r.Raw)
	}
	w.admin.Do("POST", base, apitest.Upload(bytes.Repeat([]byte("a"), 11<<20))).Want(t, 413, "too_large")
	w.admin.Do("POST", app+"/patients/"+uuid.NewString()+"/files", picture(t)).Want(t, 404, "not_found")

	reader := w.as(w.main, "patient:read")
	if fs := reader.Do("GET", base, nil).Want(t, 200, "").Body["files"].([]any); len(fs) != 2 {
		t.Fatal(fs)
	}
	if u := reader.Do("GET", base+"/"+fid, nil).Want(t, 200, "").Body["url"].(string); !strings.Contains(u, "/tenant/"+w.id+"/patients/") {
		t.Fatal(u)
	}
	reader.Do("POST", base, picture(t)).Want(t, 403, "forbidden")
	reader.Do("DELETE", base+"/"+fid, nil).Want(t, 403, "forbidden")
	other.admin.Do("GET", base, nil).Want(t, 404, "not_found")
	other.admin.Do("GET", base+"/"+fid, nil).Want(t, 404, "not_found")
	other.admin.Do("DELETE", base+"/"+fid, nil).Want(t, 404, "not_found")

	w.admin.Do("DELETE", base+"/"+fid, nil).Want(t, 200, "")
	w.admin.Do("DELETE", base+"/"+fid, nil).Want(t, 200, "")
	w.admin.Do("GET", base+"/"+fid, nil).Want(t, 404, "not_found")
	if fs := w.admin.Do("GET", base, nil).Want(t, 200, "").Body["files"].([]any); len(fs) != 1 {
		t.Fatal(fs)
	}
	if w.audited("patient.file_added") != 2 || w.audited("patient.file_opened") != 1 || w.audited("patient.file_removed") != 1 {
		t.Fatal("audit")
	}
}
