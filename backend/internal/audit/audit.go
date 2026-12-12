// Package audit writes the insert-only audit logs: the platform's, and one per hospital. Each row's hash
// covers the row before it, so an edited or deleted row shows up in Verify (gap G17).
package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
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

// seal works out the next row of a chain.
func seal(seq int64, previous []byte, e Event) (at time.Time, details, hash []byte, err error) {
	if e.Details == nil {
		e.Details = map[string]string{}
	}
	if details, err = json.Marshal(e.Details); err != nil {
		return at, nil, nil, err
	}
	at = e.At.Truncate(time.Microsecond)
	hash, err = chain(previous, hashed{seq, at.UnixMicro(), e.UserID, e.Action, e.TargetType, e.TargetID,
		e.Client.IP, e.Client.UserAgent, e.Details})
	return at, details, hash, err
}

// Platform writes one row inside the caller's transaction. Call it last: it makes other writers wait.
func Platform(ctx context.Context, tx pgx.Tx, e Event) error {
	q := auditdb.New(tx)
	head, err := q.LockHead(ctx)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	seq := head.Seq + 1
	at, details, hash, err := seal(seq, head.Hash, e)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if err := q.Insert(ctx, auditdb.InsertParams{Seq: seq, At: at, UserID: e.UserID, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, Ip: e.Client.IP, UserAgent: e.Client.UserAgent,
		Details: details, Hash: hash}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if err := q.MoveHead(ctx, auditdb.MoveHeadParams{Seq: seq, Hash: hash}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

type supportKey struct{}

// Support marks everything a request writes to a hospital's log as done by the HMS team acting as
// that user (persona access), so the hospital can tell it apart from the user's own work.
func Support(ctx context.Context, session uuid.UUID, by string) context.Context {
	return context.WithValue(ctx, supportKey{}, [2]string{session.String(), by})
}

// Tenant writes one row to a hospital's own log, the same way. Works inside InTenant and AsPlatform.
func Tenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, e Event) error {
	if v, ok := ctx.Value(supportKey{}).([2]string); ok {
		d := maps.Clone(e.Details)
		if d == nil {
			d = map[string]string{}
		}
		d["supportSession"], d["supportBy"] = v[0], v[1]
		e.Details = d
	}
	q := auditdb.New(tx)
	// The chain starts from the hospital's ID, so one hospital's rows can't pass as another's.
	if err := q.StartTenant(ctx, auditdb.StartTenantParams{TenantID: tenant, Hash: tenant[:]}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	head, err := q.LockTenantHead(ctx, tenant)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	seq := head.Seq + 1
	at, details, hash, err := seal(seq, head.Hash, e)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if err := q.InsertTenant(ctx, auditdb.InsertTenantParams{TenantID: tenant, Seq: seq, At: at, UserID: e.UserID, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, Ip: e.Client.IP, UserAgent: e.Client.UserAgent,
		Details: details, Hash: hash}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if err := q.MoveTenantHead(ctx, auditdb.MoveTenantHeadParams{TenantID: tenant, Seq: seq, Hash: hash}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// Seen reports whether this user did this from the same IP and browser before.
func Seen(ctx context.Context, db auditdb.DBTX, user uuid.UUID, action string, c httpx.Client) (bool, error) {
	return auditdb.New(db).Seen(ctx, auditdb.SeenParams{UserID: user, Action: action, Ip: c.IP, UserAgent: c.UserAgent})
}

// About gives the last 100 platform rows on one thing, newest first.
func About(ctx context.Context, db auditdb.DBTX, targetType, targetID string) ([]auditdb.AboutRow, error) {
	return auditdb.New(db).About(ctx, auditdb.AboutParams{TargetType: targetType, TargetID: targetID})
}

var ErrBroken = errors.New("the audit log was changed")

// Verify recomputes every chain. tx must be repeatable read, or rows may appear midway.
func Verify(ctx context.Context, tx pgx.Tx) error {
	q := auditdb.New(tx)
	head, err := q.ReadHead(ctx)
	if err != nil {
		return err
	}
	if err := verify([]byte{}, head.Seq, head.Hash, func(seq int64) ([]auditdb.PlatformAuditLog, error) { return q.After(ctx, seq) }); err != nil {
		return err
	}
	heads, err := q.TenantHeads(ctx)
	if err != nil {
		return err
	}
	for _, h := range heads {
		err := verify(h.TenantID[:], h.Seq, h.Hash, func(seq int64) ([]auditdb.PlatformAuditLog, error) {
			rows, err := q.TenantAfter(ctx, auditdb.TenantAfterParams{TenantID: h.TenantID, Seq: seq})
			out := make([]auditdb.PlatformAuditLog, 0, len(rows))
			for _, r := range rows {
				out = append(out, auditdb.PlatformAuditLog{Seq: r.Seq, At: r.At, UserID: r.UserID, Action: r.Action, TargetType: r.TargetType,
					TargetID: r.TargetID, Ip: r.Ip, UserAgent: r.UserAgent, Details: r.Details, Hash: r.Hash})
			}
			return out, err
		})
		if err != nil {
			return fmt.Errorf("hospital %s: %w", h.TenantID, err)
		}
	}
	return nil
}

func verify(hash []byte, last int64, want []byte, after func(seq int64) ([]auditdb.PlatformAuditLog, error)) error {
	var seq int64
	for {
		rows, err := after(seq)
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
	if seq != last || !bytes.Equal(hash, want) {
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
		if _, err := auditdb.New(db).TenantPartitions(ctx); err != nil {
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
