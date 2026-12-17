package patients

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/patients/patientsdb"
	"hms/internal/tenant"
)

var errNoCard = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This card isn't from this hospital. Search the patient by name or phone."}

// The health card's QR carries the card details in the URL fragment, which never reaches a server.
// Only this token is the hospital's: the patient's id sealed for this hospital, so a scan at
// reception opens the right record and a made-up link opens nothing.
func cardOwner(t uuid.UUID) string { return "card/" + t.String() }

// CardToken is the token a patient's card QR carries.
func (s *Service) CardToken(t, patient uuid.UUID) (string, error) {
	sealed, keyID, err := s.Box.Seal(patient[:], cardOwner(t))
	if err != nil {
		return "", fmt.Errorf("seal card: %w", err)
	}
	return keyID + "." + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *Service) cardPatient(t uuid.UUID, token string) (uuid.UUID, bool) {
	keyID, enc, ok := strings.Cut(token, ".")
	if !ok || len(token) > 200 {
		return uuid.Nil, false
	}
	sealed, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return uuid.Nil, false
	}
	plain, err := s.Box.Open(sealed, keyID, cardOwner(t))
	if err != nil {
		return uuid.Nil, false
	}
	id, err := uuid.FromBytes(plain)
	return id, err == nil
}

func (s *Service) handleCard(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var token string
	err := s.in(ctx, func(_ pgx.Tx, q *patientsdb.Queries) error {
		p, err := s.patient(ctx, q, r, false)
		if err != nil {
			return err
		}
		token, err = s.CardToken(tenant.From(ctx).ID, p.ID)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"token": token})
	return nil
}

func (s *Service) handleByCard(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := s.cardPatient(tenant.From(ctx).ID, r.URL.Query().Get("t"))
	if !ok {
		return errNoCard
	}
	err := s.in(ctx, func(_ pgx.Tx, q *patientsdb.Queries) error {
		_, err := q.Patient(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoCard
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"id": id})
	return nil
}
