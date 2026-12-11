package httpx

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"hms/internal/validate"
)

type body struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func (b *body) Validate(f validate.Fields) { f.Text("name", &b.Name, 5) }

func TestDecode(t *testing.T) {
	const j = "application/json"
	for _, c := range []struct {
		ct, in string
		status int
		field  string
	}{
		{j, `{"name":" Ravi "}`, 0, ""},
		{j + "; charset=utf-8", `{"name":"Ravi"}`, 0, ""},
		{"text/plain", `{"name":"Ravi"}`, 415, ""},
		{"", `{"name":"Ravi"}`, 415, ""},
		{j, ``, 400, ""},
		{j, `{"name":`, 400, ""},
		{j, `{"name":"Ravi"}{"name":"x"}`, 400, ""},
		{j, `{"name":"Ravi"} junk`, 400, ""},
		{j, `[]`, 400, ""},
		{j, `{"name":5}`, 422, "name"},
		{j, `{"name":"Ravi","age":"x"}`, 422, "age"},
		{j, `{"name":"Ravi","role":"owner"}`, 422, "role"},
		{j, `{}`, 422, "name"},
		{j, `null`, 422, "name"},
		{j, `{"name":null}`, 422, "name"},
		{j, `{"name":"toolong"}`, 422, "name"},
		{j, `{"name":"` + strings.Repeat("a", maxBody) + `"}`, 413, ""},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(c.in))
		r.Header.Set("Content-Type", c.ct)
		var b body
		err := Decode(httptest.NewRecorder(), r, &b)
		var e *Error
		if c.status == 0 {
			if err != nil || b.Name != "Ravi" {
				t.Errorf("%.40s: %v %q", c.in, err, b.Name)
			}
			continue
		}
		if !errors.As(err, &e) || e.Status != c.status || (c.field != "" && e.Fields[c.field] == "") {
			t.Errorf("%.40s: got %+v", c.in, err)
		}
	}
}

func TestFailHidesInternalErrors(t *testing.T) {
	w := httptest.NewRecorder()
	Fail(w, httptest.NewRequest("GET", "/", nil), errors.New("pq: secret detail"))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestClientOf(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[::1]:99"
	r.Header.Set("X-Forwarded-For", "9.9.9.9")
	r.Header["User-Agent"] = []string{"a\x00b\xff" + strings.Repeat("é", 400)}
	c := ClientOf(r)
	if c.IP != "::1" || len(c.UserAgent) > 300 || !strings.HasPrefix(c.UserAgent, "abé") || strings.ToValidUTF8(c.UserAgent, "?") != c.UserAgent {
		t.Fatalf("%+v", c)
	}
}
