// Package httpx reads and writes JSON the same way for every module.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"

	"hms/internal/validate"
)

const maxBody = 64 << 10

// Error is the only shape a failed API call returns.
type Error struct {
	Status  int             `json:"-"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Fields  validate.Fields `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Code }

func Invalid(f validate.Fields) *Error {
	return &Error{http.StatusUnprocessableEntity, "invalid_input", "Please correct the marked fields.", f}
}

func Write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Fail hides every error that isn't an *Error: details go to the log only.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		e = &Error{http.StatusInternalServerError, "server_error", "Something went wrong. Please try again.", nil}
	}
	Write(w, e.Status, map[string]any{"error": e})
}

// Body is a request body that checks itself.
type Body interface{ Validate(validate.Fields) }

// Decode reads a JSON body into dst and validates it.
func Decode(w http.ResponseWriter, r *http.Request, dst Body) error {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		return &Error{http.StatusUnsupportedMediaType, "json_only", "Send the request as JSON.", nil}
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return decodeError(err)
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return badJSON
	}
	f := validate.Fields{}
	if dst.Validate(f); len(f) > 0 {
		return Invalid(f)
	}
	return nil
}

var badJSON = &Error{http.StatusBadRequest, "bad_json", "The request isn't valid JSON.", nil}

func decodeError(err error) error {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return &Error{http.StatusRequestEntityTooLarge, "too_large", "The request is too large.", nil}
	}
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) && wrongType.Field != "" {
		return Invalid(validate.Fields{wrongType.Field: "This has the wrong type."})
	}
	if _, name, ok := strings.Cut(err.Error(), "unknown field "); ok {
		return Invalid(validate.Fields{strings.Trim(name, `"`): "This field isn't allowed."})
	}
	return badJSON
}

// Origin adds the CORS headers for an allowed page. True: it was a preflight, and is now answered.
func Origin(w http.ResponseWriter, r *http.Request, origin string) bool {
	if origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
	}
	if r.Method != http.MethodOptions {
		return false
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.WriteHeader(http.StatusNoContent)
	return true
}

// Client says who is calling, for audit rows and rate limits.
type Client struct{ IP, UserAgent string }

// ClientOf reads the socket address only: forwarding headers can be faked (step 18 trusts Caddy's).
func ClientOf(r *http.Request) Client {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	// Postgres refuses NUL and broken UTF-8.
	return Client{ip, strings.ReplaceAll(strings.ToValidUTF8(ua, ""), "\x00", "")}
}
