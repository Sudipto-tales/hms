// Package lab is the laboratory (step 19): the hospital's test list, orders from a consultation
// or the lab desk, samples with barcodes, and (19b) results, verification and reports.
package lab

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/lab/labdb"
	"hms/internal/notify"
	"hms/internal/personal"
	"hms/internal/tenant"
)

// recentDays: released and cancelled tests stay on the worklist this long.
const recentDays = 3

var (
	errNoBranch  = &httpx.Error{Status: http.StatusConflict, Code: "no_branch", Message: "Choose the branch you work at first."}
	errNoTest    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This test isn't in the lab's list."}
	errNoItem    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This lab test isn't in your list."}
	errNoPatient = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't registered here."}
	errNoDoctor  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This doctor isn't in your list."}
	errEncounter = &httpx.Error{Status: http.StatusConflict, Code: "wrong_encounter", Message: "This consultation is for another patient."}
	errCodeTaken = &httpx.Error{Status: http.StatusConflict, Code: "code_taken", Message: "Another test already has this code."}
	errMoved     = &httpx.Error{Status: http.StatusConflict, Code: "moved_on", Message: "Someone else moved this test on meanwhile. Reload the list."}
	errBilled    = &httpx.Error{Status: http.StatusConflict, Code: "already_billed", Message: "This test is already on a bill. Cancel it from Billing with a credit note."}
)

// Messages is how the lab sends reports and critical alerts (notify.Service).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

type Service struct {
	DB       *db.DB
	Gate     access.Gate
	Messages Messages
	Bell     personal.Bell
	Box      *crypto.Box
	Tenants  *tenant.Service
	Now      func() time.Time
}

func Open(data *db.DB, gate access.Gate, messages Messages, box *crypto.Box, tenants *tenant.Service) *Service {
	return &Service{DB: data, Gate: gate, Messages: messages, Box: box, Tenants: tenants, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("lab", s.Gate)
	read, order, work, setup, verify := access.Can("lab:read"), access.Can("lab:order"), access.Can("lab:result"), access.Can("lab:setup"), access.Can("lab:verify")
	in.Handle(http.MethodGet, "/lab/catalogue", setup, s.handleCatalogue)
	in.Handle(http.MethodPost, "/lab/catalogue", setup, s.handleAddTest)
	in.Handle(http.MethodPut, "/lab/catalogue/{id}", setup, s.handleSaveTest)
	in.Handle(http.MethodPost, "/lab/catalogue/import", setup, s.handleImport)
	in.Handle(http.MethodGet, "/lab/catalogue/export", setup, s.handleExport)
	in.Handle(http.MethodGet, "/lab/tests", order, s.handleOrderable)
	in.Handle(http.MethodGet, "/lab/doctors", order, s.handleDoctors)
	in.Handle(http.MethodPost, "/lab/orders", order, s.handleOrder)
	in.Handle(http.MethodGet, "/lab/orders", read, s.handleOrders)
	in.Handle(http.MethodGet, "/lab/worklist", read, s.handleWorklist)
	in.Handle(http.MethodPost, "/lab/items/{id}/collect", work, s.handleCollect)
	in.Handle(http.MethodPost, "/lab/items/{id}/start", work, s.handleStart)
	in.Handle(http.MethodPost, "/lab/items/{id}/cancel", order, s.handleCancel)
	in.Handle(http.MethodGet, "/lab/items/{id}/result", read, s.handleResult)
	in.Handle(http.MethodPost, "/lab/items/{id}/results", work, s.handleEnter)
	in.Handle(http.MethodPost, "/lab/items/{id}/verify", verify, s.handleVerify)
	in.Handle(http.MethodPost, "/lab/items/{id}/correct", verify, s.handleCorrect)
	in.Handle(http.MethodGet, "/lab/orders/{id}/report", read, s.handleReport)
	in.Handle(http.MethodPost, "/lab/report", access.Public(), s.handlePublicReport)
	in.Handle(http.MethodGet, "/lab/critical", read, s.handleCriticals)
	in.Handle(http.MethodPost, "/lab/results/{id}/ack", order, s.handleAck)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *labdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, labdb.New(tx)) })
}

// record never puts test names or results in the log: the target says which row.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, targetType string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action,
		TargetType: targetType, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// here is the branch the person works at now, which must allow perm.
func here(ctx context.Context, perm string) (uuid.UUID, error) {
	p := hospitalauth.From(ctx)
	if p.Branch == nil || !p.CanAt(perm, p.Branch) {
		return uuid.Nil, errNoBranch
	}
	return *p.Branch, nil
}
