package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/validate"
)

// accountDetails are sealed: only the label and the masked form are stored in the clear.
type accountDetails struct {
	Holder string `json:"holder"`
	Bank   string `json:"bank,omitempty"`
	Number string `json:"number,omitempty"`
	IFSC   string `json:"ifsc,omitempty"`
	Branch string `json:"branch,omitempty"`
	VPA    string `json:"vpa,omitempty"`
}

var (
	ifscPattern    = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	accountPattern = regexp.MustCompile(`^[0-9]{9,18}$`)
	vpaPattern     = regexp.MustCompile(`^[a-z0-9._-]{2,64}@[a-z]{2,32}$`)
	errNoAccount   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This account doesn't exist."}
)

type accountBody struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Holder string `json:"holder"`
	Bank   string `json:"bank"`
	Number string `json:"number"`
	IFSC   string `json:"ifsc"`
	Branch string `json:"branch"`
	VPA    string `json:"vpa"`
}

func (b *accountBody) Validate(f validate.Fields) {
	f.OneOf("kind", &b.Kind, "bank", "upi")
	f.Text("label", &b.Label, 60)
	f.Text("holder", &b.Holder, 100)
	if b.Kind == "upi" {
		b.VPA = strings.ToLower(strings.TrimSpace(b.VPA))
		if !vpaPattern.MatchString(b.VPA) {
			f.Add("vpa", "Enter a UPI ID like name@bank.")
		}
		b.Bank, b.Number, b.IFSC, b.Branch = "", "", "", ""
		return
	}
	b.VPA = ""
	f.Text("bank", &b.Bank, 80)
	if b.Number = strings.ReplaceAll(strings.TrimSpace(b.Number), " ", ""); !accountPattern.MatchString(b.Number) {
		f.Add("number", "Enter the account number: 9 to 18 digits.")
	}
	if b.IFSC = strings.ToUpper(strings.TrimSpace(b.IFSC)); !ifscPattern.MatchString(b.IFSC) {
		f.Add("ifsc", "Enter an IFSC like HDFC0001234.")
	}
	if b.Branch = strings.TrimSpace(b.Branch); b.Branch != "" {
		f.Text("branch", &b.Branch, 80)
	}
}

func (b *accountBody) masked() string {
	if b.Kind == "upi" {
		return b.VPA
	}
	return b.Bank + " ••••" + b.Number[len(b.Number)-4:]
}

type accountOut struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Label     string    `json:"label"`
	Masked    string    `json:"masked"`
	Holder    string    `json:"holder"`
	Bank      string    `json:"bank,omitempty"`
	Number    string    `json:"number,omitempty"` // in full only on the hospital's pay screen
	Last4     string    `json:"last4,omitempty"`
	IFSC      string    `json:"ifsc,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	VPA       string    `json:"vpa,omitempty"`
	Active    bool      `json:"active"`
	IsDefault bool      `json:"isDefault"`
	ByName    string    `json:"byName"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Service) openAccount(a subdb.PaymentAccount, full bool) (accountOut, error) {
	plain, err := s.Box.Open(a.Details, a.KeyID, a.ID.String())
	if err != nil {
		return accountOut{}, fmt.Errorf("account %s: %w", a.ID, err)
	}
	var d accountDetails
	if err := json.Unmarshal(plain, &d); err != nil {
		return accountOut{}, fmt.Errorf("account %s: %w", a.ID, err)
	}
	out := accountOut{ID: a.ID, Kind: a.Kind, Label: a.Label, Masked: a.Masked, Holder: d.Holder, Bank: d.Bank, IFSC: d.IFSC,
		Branch: d.Branch, VPA: d.VPA, Active: a.Active, IsDefault: a.IsDefault, ByName: a.ByName, CreatedAt: a.CreatedAt}
	if len(d.Number) >= 4 {
		out.Last4 = d.Number[len(d.Number)-4:]
	}
	if full {
		out.Number = d.Number
	}
	return out, nil
}

func (s *Service) accounts(ctx context.Context, full, activeOnly bool) ([]accountOut, error) {
	var rows []subdb.PaymentAccount
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		rows, err = q.Accounts(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	out := []accountOut{}
	for _, row := range rows {
		if activeOnly && !row.Active {
			continue
		}
		a, err := s.openAccount(row, full)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Service) handleAccounts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.accounts(r.Context(), false, false)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"accounts": list})
	return nil
}

// alertOwners: swapping where money goes is the most common fraud, so every Owner hears of each change.
func (s *Service) alertOwners(ctx context.Context, a *actor, what string) {
	owners, err := s.Team.WithPermission(ctx, platformauth.PermAccount)
	if err != nil {
		slog.ErrorContext(ctx, "owner alert", "err", err)
		return
	}
	for _, o := range owners {
		m := mailer.Message{To: o.Email, Subject: "HMS Console: receiving accounts changed", Text: fmt.Sprintf(
			"Hello %s,\n\n%s %s, at %s (India time).\n\nIf you didn't expect this, check Receiving accounts in the console at once.\n",
			o.Name, a.name(), what, s.Now().In(india).Format("2 Jan 2006, 15:04"))}
		if err := s.Mail.Send(ctx, m); err != nil {
			slog.ErrorContext(ctx, "owner alert", "err", err)
		}
	}
}

func (s *Service) handleAddAccount(w http.ResponseWriter, r *http.Request) error {
	var b accountBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, a := r.Context(), actorOf(r)
	id := uuid.New()
	plain, err := json.Marshal(accountDetails{b.Holder, b.Bank, b.Number, b.IFSC, b.Branch, b.VPA})
	if err != nil {
		return err
	}
	sealed, keyID, err := s.Box.Seal(plain, id.String())
	if err != nil {
		return fmt.Errorf("account: %w", err)
	}
	var row subdb.PaymentAccount
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		if err := q.LockAccounts(ctx); err != nil {
			return err
		}
		if row, err = q.AddAccount(ctx, subdb.AddAccountParams{ID: id, Kind: b.Kind, Label: b.Label, Masked: b.masked(), Details: sealed,
			KeyID: keyID, ByUser: a.User.ID, ByName: a.User.Name}); err != nil {
			return err
		}
		return record(ctx, tx, a, "account.added", uuid.Nil, map[string]string{"account": id.String(), "label": b.Label, "masked": b.masked(),
			"default": fmt.Sprint(row.IsDefault)})
	})
	if err != nil {
		return err
	}
	s.alertOwners(ctx, a, fmt.Sprintf("added the receiving account %q (%s)", b.Label, b.masked()))
	out, err := s.openAccount(row, false)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"account": out})
	return nil
}

func accountID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "account"))
	if err != nil {
		return id, errNoAccount
	}
	return id, nil
}

// changeAccount locks the accounts table, so two changes can't leave no default or two.
func (s *Service) changeAccount(r *http.Request, action string, f func(q *subdb.Queries, acc subdb.PaymentAccount) error) (subdb.PaymentAccount, error) {
	ctx, a := r.Context(), actorOf(r)
	id, err := accountID(r)
	if err != nil {
		return subdb.PaymentAccount{}, err
	}
	var acc subdb.PaymentAccount
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		if err := q.LockAccounts(ctx); err != nil {
			return err
		}
		acc, err = q.Account(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoAccount
		}
		if err != nil {
			return err
		}
		if err := f(q, acc); err != nil {
			return err
		}
		return record(ctx, tx, a, "account."+action, uuid.Nil, map[string]string{"account": id.String(), "label": acc.Label, "masked": acc.Masked})
	})
	return acc, err
}

func (s *Service) handleDefaultAccount(w http.ResponseWriter, r *http.Request) error {
	acc, err := s.changeAccount(r, "made_default", func(q *subdb.Queries, acc subdb.PaymentAccount) error {
		if !acc.Active {
			return &httpx.Error{Status: http.StatusConflict, Code: "inactive", Message: "Switch this account on first."}
		}
		if acc.IsDefault {
			return errDone
		}
		if err := q.ClearDefault(r.Context()); err != nil {
			return err
		}
		_, err := q.MakeDefault(r.Context(), acc.ID)
		return err
	})
	if err != nil {
		return err
	}
	s.alertOwners(r.Context(), actorOf(r), fmt.Sprintf("made %q (%s) the default receiving account, shown on every invoice", acc.Label, acc.Masked))
	return done(w, nil)
}

type activeBody struct {
	Active *bool `json:"active"`
}

func (b *activeBody) Validate(f validate.Fields) {
	if b.Active == nil {
		f.Add("active", "This is required.")
	}
}

func (s *Service) handleAccountActive(w http.ResponseWriter, r *http.Request) error {
	var b activeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	action := map[bool]string{true: "switched_on", false: "switched_off"}[*b.Active]
	acc, err := s.changeAccount(r, action, func(q *subdb.Queries, acc subdb.PaymentAccount) error {
		if acc.IsDefault {
			return &httpx.Error{Status: http.StatusConflict, Code: "is_default", Message: "Make another account the default first."}
		}
		if acc.Active == *b.Active {
			return errDone
		}
		_, err := q.SetAccountActive(r.Context(), subdb.SetAccountActiveParams{ID: acc.ID, Active: *b.Active})
		return err
	})
	if err != nil {
		return err
	}
	s.alertOwners(r.Context(), actorOf(r), fmt.Sprintf("%s the receiving account %q (%s)",
		map[bool]string{true: "switched on", false: "switched off"}[*b.Active], acc.Label, acc.Masked))
	return done(w, nil)
}
