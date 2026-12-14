package patients

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients/patientsdb"
	"hms/internal/tenant"
)

const fileLimit = 10 << 20

var (
	errNoFile = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This file isn't in the record."}
	fileChars = regexp.MustCompile(`[^\p{L}\p{N}._ ()-]+`)
)

type fileView struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	Size       int64     `json:"size"`
	UploadedAt time.Time `json:"uploadedAt"`
}

func viewOf(f patientsdb.PatientFile) fileView {
	return fileView{ID: f.ID, Name: f.Name, Type: f.Mime, Size: f.SizeBytes, UploadedAt: f.UploadedAt}
}

// fileName keeps what staff will recognise, without anything a header or page could misread.
func fileName(name, ext string) string {
	name = strings.TrimSpace(fileChars.ReplaceAllString(name, ""))
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	if name == "" {
		return "document." + ext
	}
	return name
}

func (s *Service) handleFiles(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var out []fileView
	err := s.in(ctx, func(_ pgx.Tx, q *patientsdb.Queries) error {
		p, err := s.patient(ctx, q, r, false)
		if err != nil {
			return err
		}
		fs, err := q.Files(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("files: %w", err)
		}
		out = make([]fileView, len(fs))
		for i, f := range fs {
			out[i] = viewOf(f)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"files": out})
	return nil
}

func (s *Service) handleUpload(w http.ResponseWriter, r *http.Request) error {
	ctx, t, who := r.Context(), tenant.From(r.Context()), hospitalauth.From(r.Context())
	// The patient is checked before the bytes go to storage.
	if err := s.in(ctx, func(_ pgx.Tx, q *patientsdb.Queries) error { _, err := s.patient(ctx, q, r, false); return err }); err != nil {
		return err
	}
	data, mime, ext, err := files.Document(w, r, fileLimit)
	if err != nil {
		return err
	}
	f, err := s.Files.Put(ctx, t.ID, "patients", mime, ext, data)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	var made patientsdb.PatientFile
	err = s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		p, err := s.patient(ctx, q, r, true)
		if err != nil {
			return err
		}
		if err := s.Room(ctx, tx, t, int64(len(data))); err != nil {
			return err
		}
		made, err = q.AddFile(ctx, patientsdb.AddFileParams{PatientID: p.ID, FileKey: f.Key, Name: fileName(r.URL.Query().Get("name"), ext),
			Mime: mime, SizeBytes: int64(len(data)), UploadedBy: who.User.ID})
		if err != nil {
			return fmt.Errorf("add file: %w", err)
		}
		if err := files.Record(ctx, tx, t.ID, f, who.User.ID); err != nil {
			return fmt.Errorf("record file: %w", err)
		}
		return s.record(ctx, tx, r, "file_added", p.ID, map[string]string{"file": made.ID.String(), "type": mime})
	})
	if err != nil {
		s.Files.Remove(ctx, f.Key)
		return err
	}
	httpx.Write(w, http.StatusCreated, viewOf(made))
	return nil
}

func (s *Service) file(ctx context.Context, q *patientsdb.Queries, r *http.Request, p uuid.UUID) (patientsdb.PatientFile, error) {
	id, err := uuid.Parse(chi.URLParam(r, "file"))
	if err != nil {
		return patientsdb.PatientFile{}, errNoFile
	}
	f, err := q.File(ctx, patientsdb.FileParams{PatientID: p, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return f, errNoFile
	}
	if err != nil {
		return f, fmt.Errorf("file: %w", err)
	}
	return f, nil
}

func (s *Service) handleFile(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var link string
	err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		p, err := s.patient(ctx, q, r, false)
		if err != nil {
			return err
		}
		f, err := s.file(ctx, q, r, p.ID)
		if err != nil {
			return err
		}
		if link, err = s.Files.Link(ctx, f.FileKey); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "file_opened", p.ID, map[string]string{"file": f.ID.String()})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"url": link})
	return nil
}

func (s *Service) handleRemoveFile(w http.ResponseWriter, r *http.Request) error {
	ctx, who := r.Context(), hospitalauth.From(r.Context())
	err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		p, err := s.patient(ctx, q, r, true)
		if err != nil {
			return err
		}
		f, err := s.file(ctx, q, r, p.ID)
		if errors.Is(err, errNoFile) {
			return nil // already removed: a second click changes nothing
		}
		if err != nil {
			return err
		}
		if _, err := q.RemoveFile(ctx, patientsdb.RemoveFileParams{PatientID: p.ID, ID: f.ID, RemovedBy: &who.User.ID}); err != nil {
			return fmt.Errorf("remove file: %w", err)
		}
		return s.record(ctx, tx, r, "file_removed", p.ID, map[string]string{"file": f.ID.String()})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}
