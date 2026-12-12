package hospitalauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"log/slog"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/password"
	"hms/internal/tenant"
)

// The second check (Doc 11 G7): an admin on a new device proves it's them by phone, security question
// or emailed code. Its state is one Redis hash, found by a ticket that only the browser holds.
const (
	checkFor   = 15 * time.Minute
	codeFor    = 5 * time.Minute
	qrFor      = 2 * time.Minute
	resendWait = 30 * time.Second
	checkTries = 5
)

var (
	errTicket = &httpx.Error{Status: http.StatusUnauthorized, Code: "ticket_expired", Message: "This took too long or had too many wrong tries. Please sign in again."}
	errDenied = &httpx.Error{Status: http.StatusForbidden, Code: "sign_in_denied", Message: "This sign-in was stopped from the phone."}
	errCode   = &httpx.Error{Status: http.StatusUnauthorized, Code: "bad_code", Message: "That code is wrong or has expired."}
	errAnswer = &httpx.Error{Status: http.StatusUnauthorized, Code: "bad_answer", Message: "That answer doesn’t match."}
	errLink   = &httpx.Error{Status: http.StatusGone, Code: "link_expired", Message: "Get a new QR code on your computer and scan again."}
)

// check is what the sign-in page learns after the right password.
type check struct {
	Ticket   string `json:"ticket"`
	Name     string `json:"name"`
	Email    string `json:"email"`    // masked
	Question string `json:"question"` // its key; empty: none saved
}

func maskEmail(email string) string {
	name, domain, _ := strings.Cut(email, "@")
	r := []rune(name)
	return string(r[:1]) + "•••" + string(r[len(r)-1:]) + "@" + domain
}

// Under the hospital's session prefix, so switching the hospital off ends checks too.
func redisKey(t tenant.Tenant, what, token string) string {
	sum := sha256.Sum256([]byte(token))
	return tenant.SessionRealm(t.ID) + ":" + what + ":" + hex.EncodeToString(sum[:])
}

func (s *Service) newCheck(ctx context.Context, t tenant.Tenant, u hospitaldb.User, c httpx.Client) (*check, error) {
	ticket := rand.Text() + rand.Text()
	key := redisKey(t, "check", ticket)
	_, err := s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key, "uid", u.ID.String(), "ip", c.IP, "agent", c.UserAgent)
		p.Expire(ctx, key, checkFor)
		return nil
	})
	out := &check{Ticket: ticket, Name: u.Name, Email: maskEmail(u.Email)}
	if u.Question != nil {
		out.Question = *u.Question
	}
	return out, err
}

// Counts the try before anything is checked, so parallel guesses can't exceed the limit.
var readCheck = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return {} end
if ARGV[1] == '1' and redis.call('HINCRBY', KEYS[1], 'tries', 1) > tonumber(ARGV[2]) then redis.call('DEL', KEYS[1]) return {} end
return redis.call('HGETALL', KEYS[1])`)

// Never brings back a check that has ended.
var setFields = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], unpack(ARGV))
return 1`)

var moveField = redis.NewScript(`
if redis.call('HGET', KEYS[1], ARGV[1]) ~= ARGV[2] then return 0 end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[3])
return 1`)

// pending is one check under way.
type pending struct {
	key    string
	fields map[string]string
	user   hospitaldb.User
}

func (p pending) client() httpx.Client {
	return httpx.Client{IP: p.fields["ip"], UserAgent: p.fields["agent"]}
}

func (p pending) until(field string) time.Time {
	n, _ := strconv.ParseInt(p.fields[field], 10, 64)
	return time.UnixMilli(n)
}

func (s *Service) read(ctx context.Context, t tenant.Tenant, key string, countTry bool) (p pending, err error) {
	try := 0
	if countTry {
		try = 1
	}
	v, err := readCheck.Run(ctx, s.Redis, []string{key}, try, checkTries).StringSlice()
	if err != nil {
		return p, fmt.Errorf("read check: %w", err)
	}
	p = pending{key: key, fields: map[string]string{}}
	for i := 0; i+1 < len(v); i += 2 {
		p.fields[v[i]] = v[i+1]
	}
	id, err := uuid.Parse(p.fields["uid"])
	if err != nil {
		return p, errTicket
	}
	if p.fields["phone"] == "denied" {
		return p, errDenied
	}
	who, err := s.person(ctx, t, id)
	if err != nil {
		return p, err
	}
	if p.user = who.User; p.user.Status != "active" || s.locked(p.user) {
		return p, errTicket
	}
	return p, nil
}

func (s *Service) byTicket(ctx context.Context, t tenant.Tenant, ticket string, countTry bool) (pending, error) {
	return s.read(ctx, t, redisKey(t, "check", ticket), countTry)
}

func (s *Service) set(ctx context.Context, p pending, fields ...any) error {
	n, err := setFields.Run(ctx, s.Redis, []string{p.key}, fields...).Int()
	if err == nil && n == 0 {
		err = errTicket
	}
	return err
}

func (s *Service) move(ctx context.Context, p pending, field, from, to string) (bool, error) {
	n, err := moveField.Run(ctx, s.Redis, []string{p.key}, field, from, to).Int()
	return n == 1, err
}

func (s *Service) drop(ctx context.Context, p pending) error { return s.Redis.Del(ctx, p.key).Err() }

// wrong counts against the account too, so a new ticket doesn't bring new guesses.
func (s *Service) wrong(ctx context.Context, t tenant.Tenant, p pending, action string, c httpx.Client, reply error) error {
	locked, err := s.fail(ctx, t, p.user, action, c)
	if err != nil {
		return err
	}
	if locked {
		_ = s.drop(context.WithoutCancel(ctx), p)
		return errTicket
	}
	return reply
}

// pass signs the browser in and trusts it for 30 days. Of several identical submits only one gets through.
func (s *Service) pass(ctx context.Context, t tenant.Tenant, p pending, how, device string, c httpx.Client) (*signedIn, error) {
	return s.finish(ctx, t, p.user.ID, finishing{how: how, device: device, trust: true, client: c, otherwise: errTicket,
		claim: func(ctx context.Context) error {
			n, err := s.Redis.Del(ctx, p.key).Result()
			if err == nil && n != 1 {
				err = errTicket
			}
			return err
		}})
}

// Codes by email, for the computer ("desk") and for the phone.

func sealCode(p pending, code string) string {
	sum := sha256.Sum256([]byte(p.key + code))
	return hex.EncodeToString(sum[:])
}

// sendCode returns how many seconds until another may be sent. Asking sooner sends nothing.
func (s *Service) sendCode(ctx context.Context, t tenant.Tenant, p pending, place string) (wait int, err error) {
	if left := p.until(place + "_sent").Add(resendWait).Sub(s.Now()); left > 0 {
		return int(left.Seconds()) + 1, nil
	}
	if err := s.allow(ctx, "hospital:"+t.ID.String()+":send:"+p.user.ID.String(), 10); err != nil {
		return 0, err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return 0, err
	}
	code := fmt.Sprintf("%06d", n)
	if err := s.set(ctx, p, place+"_code", sealCode(p, code), place+"_until", s.Now().Add(codeFor).UnixMilli(), place+"_sent", s.Now().UnixMilli()); err != nil {
		return 0, err
	}
	err = s.Mail.Send(ctx, mailer.Message{To: p.user.Email, Subject: "Your " + t.Name + " sign-in code", Text: fmt.Sprintf(
		"Hello %s,\n\nYour sign-in code is %s. It works for 5 minutes.\n\nDevice: %s\nIP address: %s\n\nNever share this code. If you aren't signing in, someone knows your password: tell HMS support.",
		p.user.Name, code, deviceName(p.fields["agent"]), p.fields["ip"])})
	if err != nil {
		slog.Error("sign-in code not sent", "user", p.user.ID, "err", err)
		return 0, errors.Join(errMail, s.set(ctx, p, place+"_sent", 0))
	}
	return int(resendWait.Seconds()), nil
}

func (s *Service) codeOK(p pending, place, code string) bool {
	want := p.fields[place+"_code"]
	return want != "" && p.until(place+"_until").After(s.Now()) &&
		subtle.ConstantTimeCompare([]byte(want), []byte(sealCode(p, code))) == 1
}

func (s *Service) emailCode(ctx context.Context, t tenant.Tenant, ticket string) (wait int, err error) {
	p, err := s.byTicket(ctx, t, ticket, false)
	if err != nil {
		return 0, err
	}
	return s.sendCode(ctx, t, p, "desk")
}

// verifyEmail answers the right code with the sum to solve.
func (s *Service) verifyEmail(ctx context.Context, t tenant.Tenant, ticket, code string, c httpx.Client) (sum string, err error) {
	p, err := s.byTicket(ctx, t, ticket, true)
	if err != nil {
		return "", err
	}
	if !s.codeOK(p, "desk", code) {
		return "", s.wrong(ctx, t, p, "login.code_failed", c, errCode)
	}
	return s.newSum(ctx, p, "desk_code", "")
}

func (s *Service) newSum(ctx context.Context, p pending, also ...any) (string, error) {
	pick := func(low, high int64) (int64, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(high-low+1))
		if err != nil {
			return 0, err
		}
		return low + n.Int64(), nil
	}
	op, err1 := pick(0, 2)
	a, err2 := pick(20, 49)
	b, err3 := pick(2, 15)
	if err := errors.Join(err1, err2, err3); err != nil {
		return "", err
	}
	text, answer := fmt.Sprintf("%d + %d", a, b), a+b
	switch op {
	case 1:
		text, answer = fmt.Sprintf("%d − %d", a, b), a-b
	case 2:
		a, b = a%11+2, b%8+2
		text, answer = fmt.Sprintf("%d × %d", a, b), a*b
	}
	return text, s.set(ctx, p, append([]any{"sum", answer}, also...)...)
}

// solve gives a new sum when the answer is wrong. No answer only asks for a new sum.
func (s *Service) solve(ctx context.Context, t tenant.Tenant, ticket, answer, device string, c httpx.Client) (in *signedIn, sum string, err error) {
	p, err := s.byTicket(ctx, t, ticket, answer != "")
	if err != nil {
		return nil, "", err
	}
	if p.fields["sum"] == "" {
		return nil, "", errTicket
	}
	if answer != "" && answer == p.fields["sum"] {
		in, err = s.pass(ctx, t, p, "email", device, c)
		return in, "", err
	}
	sum, err = s.newSum(ctx, p)
	return nil, sum, err
}

func (s *Service) answerQuestion(ctx context.Context, t tenant.Tenant, ticket, answer, device string, c httpx.Client) (*signedIn, error) {
	p, err := s.byTicket(ctx, t, ticket, true)
	if err != nil {
		return nil, err
	}
	hash := ""
	if p.user.AnswerHash != nil {
		hash = *p.user.AnswerHash
	}
	ok, err := password.Verify(ctx, tidy(answer), hash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, s.wrong(ctx, t, p, "login.answer_failed", c, errAnswer)
	}
	return s.pass(ctx, t, p, "question", device, c)
}

// The phone. Its state: waiting → scanned → approved or denied.

// newQR gives the address to open on the phone. Earlier ones stop working.
func (s *Service) newQR(ctx context.Context, t tenant.Tenant, ticket string) (url, image string, err error) {
	p, err := s.byTicket(ctx, t, ticket, false)
	if err != nil {
		return "", "", err
	}
	token := rand.Text() + rand.Text()
	link := redisKey(t, "phone", token)
	if err := s.Redis.Set(ctx, link, p.key, checkFor).Err(); err != nil {
		return "", "", err
	}
	if err := s.set(ctx, p, "link", link, "link_until", s.Now().Add(qrFor).UnixMilli(), "phone", "waiting", "phone_code", "", "phone_sent", 0); err != nil {
		return "", "", err
	}
	url = s.Tenants.URL(t) + "/verify#" + token // after "#" it never reaches a server log
	image, err = qrImage(url)
	return url, image, err
}

func qrImage(text string) (string, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return "", err
	}
	if code, err = barcode.Scale(code, 360, 360); err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, code); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

// progress is what the computer asks while the phone is busy.
func (s *Service) progress(ctx context.Context, t tenant.Tenant, ticket, device string, c httpx.Client) (in *signedIn, state string, err error) {
	p, err := s.byTicket(ctx, t, ticket, false)
	if errors.Is(err, errDenied) {
		return nil, "", errors.Join(err, s.drop(ctx, p))
	}
	if err != nil {
		return nil, "", err
	}
	state = p.fields["phone"]
	switch {
	case state == "approved":
		in, err = s.pass(ctx, t, p, "phone", device, c)
		return in, "", err
	case state == "" || !p.until("link_until").After(s.Now()):
		return nil, "expired", nil
	}
	return nil, state, nil
}

func (s *Service) byLink(ctx context.Context, t tenant.Tenant, token string, countTry bool) (pending, error) {
	link := redisKey(t, "phone", token)
	key, err := s.Redis.Get(ctx, link).Result()
	if errors.Is(err, redis.Nil) {
		return pending{}, errLink
	}
	if err != nil {
		return pending{}, err
	}
	p, err := s.read(ctx, t, key, countTry)
	if errors.Is(err, errTicket) || errors.Is(err, errDenied) {
		return p, errLink
	}
	if err != nil {
		return p, err
	}
	state := p.fields["phone"]
	if p.fields["link"] != link || !p.until("link_until").After(s.Now()) || (state != "waiting" && state != "scanned") {
		return p, errLink
	}
	return p, nil
}

type scanned struct {
	Name   string    `json:"name"`
	Device string    `json:"device"`
	IP     string    `json:"ip"`
	At     time.Time `json:"at"`
	SentTo string    `json:"sentTo"`
	Wait   int       `json:"wait"`
}

// openLink shows who is signing in, and sends the code the first time.
func (s *Service) openLink(ctx context.Context, t tenant.Tenant, token string) (scanned, error) {
	p, err := s.byLink(ctx, t, token, false)
	if err != nil {
		return scanned{}, err
	}
	first, err := s.move(ctx, p, "phone", "waiting", "scanned")
	if err != nil {
		return scanned{}, err
	}
	if first { // time to type the code
		if err := s.set(ctx, p, "link_until", s.Now().Add(codeFor).UnixMilli()); err != nil {
			return scanned{}, err
		}
	}
	wait, err := s.sendPhoneCode(ctx, t, p, first)
	return scanned{p.user.Name, deviceName(p.fields["agent"]), p.fields["ip"], s.Now(), maskEmail(p.user.Email), wait}, err
}

func (s *Service) sendPhoneCode(ctx context.Context, t tenant.Tenant, p pending, send bool) (int, error) {
	if !send && p.fields["phone_code"] != "" {
		return max(0, int(p.until("phone_sent").Add(resendWait).Sub(s.Now()).Seconds())), nil
	}
	return s.sendCode(ctx, t, p, "phone")
}

func (s *Service) resendPhone(ctx context.Context, t tenant.Tenant, token string) (wait int, err error) {
	p, err := s.byLink(ctx, t, token, false)
	if err != nil {
		return 0, err
	}
	return s.sendCode(ctx, t, p, "phone")
}

func (s *Service) approve(ctx context.Context, t tenant.Tenant, token, code string, c httpx.Client) error {
	p, err := s.byLink(ctx, t, token, true)
	if err != nil {
		return err
	}
	if !s.codeOK(p, "phone", code) {
		if err := s.wrong(ctx, t, p, "login.code_failed", c, errCode); !errors.Is(err, errTicket) {
			return err
		}
		return errLink
	}
	ok, err := s.move(ctx, p, "phone", "scanned", "approved")
	if err != nil {
		return err
	}
	if !ok {
		return errLink
	}
	return s.log(ctx, t, s.event(&p.user.ID, "login.phone_approved", c, map[string]string{"forIP": p.fields["ip"]}))
}

// deny is "This wasn't me": the computer can't go on, and every admin hears of it.
func (s *Service) deny(ctx context.Context, t tenant.Tenant, token string, c httpx.Client) error {
	p, err := s.byLink(ctx, t, token, false)
	if err != nil {
		return err
	}
	ok, err := s.move(ctx, p, "phone", p.fields["phone"], "denied")
	if err != nil {
		return err
	}
	if !ok {
		return errLink
	}
	var admins []hospitaldb.User
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		if admins, err = q.Admins(ctx, t.ID); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&p.user.ID, "login.denied", c, map[string]string{"forIP": p.fields["ip"]}))
	})
	if err != nil {
		return err
	}
	from := p.client()
	for _, a := range admins {
		if a.Status != "active" {
			continue
		}
		s.alert(a.Email, "A sign-in to "+t.Name+" was blocked", fmt.Sprintf(
			"Hello %s,\n\nSomeone who knows the password of %s tried to sign in. It was stopped with “This wasn't me”.\n\nTime: %s\nIP address: %s\nDevice: %s\n\nThat password should be changed: contact HMS support.",
			a.Name, p.user.Name, clock(s.Now()), from.IP, deviceName(from.UserAgent)))
	}
	return nil
}
