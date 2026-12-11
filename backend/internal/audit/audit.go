// Package audit writes the platform's insert-only audit log. Each row's hash covers the row before
// it, so an edited or deleted row shows up in Verify (gap G17).
package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hms/internal/audit/auditdb"
	"hms/internal/httpx"
)

type Event struct {
	At         time.Time
	UserID     *uuid.UUID // nil: not signed in, or the system
	Action     string
	TargetType string
	TargetID   string
	Client     httpx.Client
	Details    map[string]string // never secrets, never patient data
}

type hashed struct {
	Seq        int64
	At         int64 // microseconds, Postgres's precision
	UserID     *uuid.UUID
	Action     string
	TargetType string
	TargetID   string
	IP         string
	UserAgent  string
	Details    map[string]string
}

func chain(previous []byte, h hashed) ([]byte, error) {
	b, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(append(bytes.Clone(previous), b...))
	return sum[:], nil
}

// Platform writes one row inside the caller's transaction. Call it last: it makes other writers wait.
func Platform(ctx context.Context, tx pgx.Tx, e Event) error {
	q := auditdb.New(tx)
	head, err := q.LockHead(ctx)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if e.Details == nil {
		e.Details = map[string]string{}
	}
	details, err := json.Marshal(e.Details)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	at := e.At.Truncate(time.Microsecond)
	hash, err := chain(head.Hash, hashed{head.Seq + 1, at.UnixMicro(), e.UserID, e.Action, e.TargetType, e.TargetID,
		e.Client.IP, e.Client.UserAgent, e.Details})
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if err := q.Insert(ctx, auditdb.InsertParams{Seq: head.Seq + 1, At: at, UserID: e.UserID, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, Ip: e.Client.IP, UserAgent: e.Client.UserAgent,
		Details: details, Hash: hash}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if err := q.MoveHead(ctx, auditdb.MoveHeadParams{Seq: head.Seq + 1, Hash: hash}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// Seen reports whether this user did this from the same IP and browser before.
func Seen(ctx context.Context, db auditdb.DBTX, user uuid.UUID, action string, c httpx.Client) (bool, error) {
	return auditdb.New(db).Seen(ctx, auditdb.SeenParams{UserID: user, Action: action, Ip: c.IP, UserAgent: c.UserAgent})
}

var ErrBroken = errors.New("the audit log was changed")

// Verify recomputes the whole chain. tx must be repeatable read, or rows may appear midway.
func Verify(ctx context.Context, tx pgx.Tx) error {
	q := auditdb.New(tx)
	head, err := q.ReadHead(ctx)
	if err != nil {
		return err
	}
	var seq int64
	hash := []byte{}
	for {
		rows, err := q.After(ctx, seq)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		for _, r := range rows {
			var details map[string]string
			if err := json.Unmarshal(r.Details, &details); err != nil {
				return fmt.Errorf("%w: row %d", ErrBroken, r.Seq)
			}
			hash, err = chain(hash, hashed{r.Seq, r.At.UnixMicro(), r.UserID, r.Action, r.TargetType, r.TargetID,
				r.Ip, r.UserAgent, details})
			if err != nil {
				return err
			}
			if r.Seq != seq+1 || !bytes.Equal(hash, r.Hash) {
				return fmt.Errorf("%w: row %d", ErrBroken, r.Seq)
			}
			seq = r.Seq
		}
	}
	if seq != head.Seq || !bytes.Equal(hash, head.Hash) {
		return fmt.Errorf("%w: rows missing after %d", ErrBroken, seq)
	}
	return nil
}

const TaskMaintain = "audit:maintain"

// Maintain is the nightly job: next months' partitions, then the chain check.
func Maintain(db *pgxpool.Pool) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		if _, err := auditdb.New(db).Partitions(ctx); err != nil {
			return fmt.Errorf("audit partitions: %w", err)
		}
		err := pgx.BeginTxFunc(ctx, db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
			func(tx pgx.Tx) error { return Verify(ctx, tx) })
		if errors.Is(err, ErrBroken) {
			slog.Error("AUDIT CHAIN BROKEN", "err", err)
			return fmt.Errorf("%w: %w", err, asynq.SkipRetry)
		}
		return err
	}
}
