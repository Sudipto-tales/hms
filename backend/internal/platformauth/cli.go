package platformauth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/platformauth/authdb"
	"hms/internal/validate"
)

var cliClient = httpx.Client{UserAgent: "hms command line"}

// CreateOwner makes the first Owner; after that, Owners invite each other from the console.
func (s *Service) CreateOwner(ctx context.Context, name, email string) (link string, sent bool, err error) {
	f := validate.Fields{}
	f.Text("name", &name, 100)
	f.Email("email", &email)
	if len(f) > 0 {
		return "", false, fmt.Errorf("invalid input: %v", f)
	}
	var u authdb.PlatformUser
	var token string
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		owners, err := q.ActiveOwners(ctx)
		if err != nil {
			return err
		}
		if len(owners) > 0 {
			return errors.New("an Owner already exists: invite others from the console")
		}
		u, err = q.CreateUser(ctx, authdb.CreateUserParams{Name: name, Email: email, Role: RoleOwner})
		if errors.Is(err, pgx.ErrNoRows) {
			if u, err = q.UserByEmail(ctx, email); err != nil {
				return err
			}
			if u.Role != RoleOwner || u.Status != "invited" {
				return errors.New("this email belongs to a team member who isn't an invited Owner")
			}
		}
		if err != nil {
			return err
		}
		if token, err = s.issueInvite(ctx, tx, u.ID, nil); err != nil {
			return err
		}
		return audit.Platform(ctx, tx, s.event(&u.ID, "platform.owner.created", cliClient, nil))
	})
	if err != nil {
		return "", false, err
	}
	return s.inviteLink(token), s.mailInvite(ctx, u, token), nil
}

// ResetMFA sends the person back through setup. The password goes too, so knowing it alone isn't
// enough to enrol a new phone.
func (s *Service) ResetMFA(ctx context.Context, email string) (link string, sent bool, err error) {
	var u authdb.PlatformUser
	var token string
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		found, err := q.UserByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("no team member has this email")
		}
		if err != nil {
			return err
		}
		if u, err = q.LockUser(ctx, found.ID); err != nil {
			return err
		}
		if u.Status == "disabled" {
			return errors.New("this account is disabled")
		}
		if err := q.ResetToInvited(ctx, u.ID); err != nil {
			return err
		}
		if err := q.DeleteRecoveryCodes(ctx, u.ID); err != nil {
			return err
		}
		if token, err = s.issueInvite(ctx, tx, u.ID, nil); err != nil {
			return err
		}
		return audit.Platform(ctx, tx, s.event(&u.ID, "platform.mfa.reset", cliClient, nil))
	})
	if err != nil {
		return "", false, err
	}
	if err := s.Sessions.EndAll(ctx, u.ID); err != nil {
		return "", false, err
	}
	return s.inviteLink(token), s.mailInvite(ctx, u, token), nil
}
