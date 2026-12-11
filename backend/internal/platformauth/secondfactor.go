package platformauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"image/png"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"hms/internal/platformauth/authdb"
	"hms/internal/validate"
)

const recoveryCodes = 10

var (
	totpCode     = regexp.MustCompile(`^[0-9]{6}$`)
	recoveryCode = regexp.MustCompile(`^[A-Z2-7]{16}$`)
)

// checkCode tidies a typed code: people paste "123 456" or a recovery code in lowercase.
func checkCode(f validate.Fields, s *string, recoveryToo bool) {
	*s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(*s))
	switch {
	case *s == "":
		f.Add("code", "This is required.")
	case totpCode.MatchString(*s), recoveryToo && recoveryCode.MatchString(*s):
	default:
		f.Add("code", "Enter the 6-digit code from your authenticator app.")
	}
}

// matchStep returns the 30-second step the code belongs to; one step either side allows for clock drift.
func matchStep(secret, code string, now time.Time) (step int64, ok bool, err error) {
	for _, drift := range []time.Duration{0, -30 * time.Second, 30 * time.Second} {
		at := now.Add(drift)
		want, err := totp.GenerateCode(secret, at)
		if err != nil {
			return 0, false, err
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return at.Unix() / 30, true, nil
		}
	}
	return 0, false, nil
}

func newTOTP(email string) (secret, url, qr string, err error) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "HMS Console", AccountName: email})
	if err != nil {
		return "", "", "", err
	}
	img, err := key.Image(240, 240)
	if err != nil {
		return "", "", "", err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return "", "", "", err
	}
	return key.Secret(), key.URL(), "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

func (s *Service) mfaSecret(u authdb.PlatformUser) (string, error) {
	if u.MfaKeyID == nil {
		return "", fmt.Errorf("user %s has no authenticator", u.ID)
	}
	b, err := s.Box.Open(u.MfaSecret, *u.MfaKeyID, u.ID.String())
	return string(b), err
}

// useSecondFactor spends the code, so the same one never works twice.
func (s *Service) useSecondFactor(ctx context.Context, tx pgx.Tx, u authdb.PlatformUser, code string) (ok, recovery bool, err error) {
	q := authdb.New(tx)
	if recoveryCode.MatchString(code) {
		n, err := q.UseRecoveryCode(ctx, authdb.UseRecoveryCodeParams{UserID: u.ID, CodeHash: hashRecovery(u.ID, code), At: s.Now()})
		return n == 1, true, err
	}
	secret, err := s.mfaSecret(u)
	if err != nil {
		return false, false, err
	}
	step, ok, err := matchStep(secret, code, s.Now())
	if err != nil || !ok {
		return false, false, err
	}
	n, err := q.UseMFAStep(ctx, authdb.UseMFAStepParams{ID: u.ID, MfaLastStep: step})
	return n == 1, false, err
}

func hashRecovery(user uuid.UUID, code string) []byte {
	sum := sha256.Sum256([]byte(user.String() + code))
	return sum[:]
}

func newRecoveryCodes(ctx context.Context, q *authdb.Queries, user uuid.UUID) ([]string, error) {
	if err := q.DeleteRecoveryCodes(ctx, user); err != nil {
		return nil, err
	}
	var out []string
	for range recoveryCodes {
		c := rand.Text()[:16]
		if err := q.AddRecoveryCode(ctx, authdb.AddRecoveryCodeParams{UserID: user, CodeHash: hashRecovery(user, c)}); err != nil {
			return nil, err
		}
		out = append(out, c[:4]+"-"+c[4:8]+"-"+c[8:12]+"-"+c[12:])
	}
	return out, nil
}
