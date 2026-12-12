package platformauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/httpx"

	"hms/internal/platformauth/authdb"
)

// Member is a console user as other modules see them.
type Member struct {
	ID    uuid.UUID
	Name  string
	Email string
	Role  string
}

// WithPermission lists the active members whose role holds perm: who can approve, who to alert.
func (s *Service) WithPermission(ctx context.Context, perm string) ([]Member, error) {
	users, err := authdb.New(s.DB).Users(ctx)
	if err != nil {
		return nil, fmt.Errorf("team: %w", err)
	}
	var out []Member
	for _, u := range users {
		if u.Status == "active" && Can(u.Role, perm) {
			out = append(out, Member{u.ID, u.Name, u.Email, u.Role})
		}
	}
	return out, nil
}

var (
	errNoMember  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This person isn't on the team."}
	errYourself  = &httpx.Error{Status: http.StatusConflict, Code: "not_yourself", Message: "Ask another Owner to change your own account."}
	errLastOwner = &httpx.Error{Status: http.StatusConflict, Code: "last_owner", Message: "The console needs at least one active Owner. Make someone else an Owner first."}
	errNoChange  = &httpx.Error{Status: http.StatusConflict, Code: "no_change", Message: "Nothing to change."}
)

// change runs one Owner action on another member, with the owners locked so two Owners can't
// remove each other at once and leave nobody in charge.
func (s *Service) change(ctx context.Context, p Principal, id uuid.UUID, action string, c httpx.Client,
	f func(tx pgx.Tx, q *authdb.Queries, u authdb.PlatformUser) (details map[string]string, err error)) (u authdb.PlatformUser, err error) {
	if id == p.User.ID {
		return u, errYourself
	}
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		owners, err := q.LockOwners(ctx)
		if err != nil {
			return err
		}
		if u, err = q.LockUser(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return errNoMember
		} else if err != nil {
			return err
		}
		before := u
		details, err := f(tx, q, u)
		if err != nil {
			return err
		}
		if u, err = q.User(ctx, id); err != nil {
			return err
		}
		if leavesNoOwner(before, u, len(owners)) {
			return errLastOwner
		}
		e := s.event(&p.User.ID, action, c, details)
		e.TargetID = id.String()
		return audit.Platform(ctx, tx, e)
	})
	return u, err
}

func (s *Service) setRole(ctx context.Context, p Principal, id uuid.UUID, role string, c httpx.Client) (authdb.PlatformUser, error) {
	u, err := s.change(ctx, p, id, "platform.team.role_changed", c, func(_ pgx.Tx, q *authdb.Queries, u authdb.PlatformUser) (map[string]string, error) {
		if u.Role == role {
			return nil, errNoChange
		}
		return map[string]string{"from": u.Role, "to": role}, q.SetRole(ctx, authdb.SetRoleParams{ID: u.ID, Role: role})
	})
	if err != nil {
		return u, err
	}
	// A session carries what its role allowed when it began.
	return u, s.Sessions.EndAll(context.WithoutCancel(ctx), id)
}

func (s *Service) disable(ctx context.Context, p Principal, id uuid.UUID, c httpx.Client) (authdb.PlatformUser, error) {
	u, err := s.change(ctx, p, id, "platform.team.disabled", c, func(_ pgx.Tx, q *authdb.Queries, u authdb.PlatformUser) (map[string]string, error) {
		if u.Status == "disabled" {
			return nil, errNoChange
		}
		if err := q.RevokeInvites(ctx, authdb.RevokeInvitesParams{UserID: u.ID, At: s.Now()}); err != nil {
			return nil, err
		}
		return map[string]string{"was": u.Status}, q.SetStatus(ctx, authdb.SetStatusParams{ID: u.ID, Status: "disabled"})
	})
	if err != nil {
		return u, err
	}
	return u, s.Sessions.EndAll(context.WithoutCancel(ctx), id)
}

// enable brings a member back as they were: active if they had finished setting up, else invited
// (an Owner then sends a new invite).
func (s *Service) enable(ctx context.Context, p Principal, id uuid.UUID, c httpx.Client) (authdb.PlatformUser, error) {
	return s.change(ctx, p, id, "platform.team.enabled", c, func(_ pgx.Tx, q *authdb.Queries, u authdb.PlatformUser) (map[string]string, error) {
		if u.Status != "disabled" {
			return nil, errNoChange
		}
		to := "invited"
		if u.PasswordHash != nil && u.MfaEnabledAt != nil {
			to = "active"
		}
		return map[string]string{"to": to}, q.SetStatus(ctx, authdb.SetStatusParams{ID: u.ID, Status: to})
	})
}

func (s *Service) unlock(ctx context.Context, p Principal, id uuid.UUID, c httpx.Client) (authdb.PlatformUser, error) {
	return s.change(ctx, p, id, "platform.team.unlocked", c, func(_ pgx.Tx, q *authdb.Queries, u authdb.PlatformUser) (map[string]string, error) {
		if !s.locked(u) && u.FailedCount == 0 {
			return nil, errNoChange
		}
		return nil, q.Unlock(ctx, u.ID)
	})
}

// resetMFA is for a lost phone: the member starts again from a new invite link, password and
// authenticator both, because whoever has the phone may also know the password.
func (s *Service) resetMFA(ctx context.Context, p Principal, id uuid.UUID, c httpx.Client) (u authdb.PlatformUser, sent bool, err error) {
	var token string
	u, err = s.change(ctx, p, id, "platform.team.mfa_reset", c, func(tx pgx.Tx, q *authdb.Queries, u authdb.PlatformUser) (map[string]string, error) {
		if u.Status != "active" {
			return nil, &httpx.Error{Status: http.StatusConflict, Code: "not_active", Message: "Only an active member's 2-step can be reset."}
		}
		if err := q.ResetToInvited(ctx, u.ID); err != nil {
			return nil, err
		}
		if err := q.DeleteRecoveryCodes(ctx, u.ID); err != nil {
			return nil, err
		}
		var err error
		token, err = s.issueInvite(ctx, tx, u.ID, &p.User.ID)
		return nil, err
	})
	if err != nil {
		return u, false, err
	}
	if err := s.Sessions.EndAll(context.WithoutCancel(ctx), id); err != nil {
		return u, false, err
	}
	return u, s.mailInvite(ctx, u, token), nil
}

func leavesNoOwner(before, after authdb.PlatformUser, activeOwners int) bool {
	was := before.Role == RoleOwner && before.Status == "active"
	is := after.Role == RoleOwner && after.Status == "active"
	return was && !is && activeOwners <= 1
}
