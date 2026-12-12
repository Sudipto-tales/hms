package platformauth

import (
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"hms/internal/platformauth/authdb"
	"hms/internal/validate"
)

func TestRoleMatrix(t *testing.T) { // Doc 08 §3.1 and gap G5
	want := map[string]string{ // owner finance support viewer developer
		PermView: "ofsvd", PermTenant: "o", PermPlan: "o", PermPayment: "of", PermSubscription: "of",
		PermAccountView: "of", PermAccount: "o", PermReset: "os", PermPersona: "os", PermTeam: "o",
		PermSystem: "od", PermHealth: "osvd", PermDeploy: "od", PermKYC: "of",
	}
	for perm, roles := range want {
		for _, role := range Roles {
			allowed := false
			for _, c := range roles {
				allowed = allowed || rune(role[0]) == c
			}
			if Can(role, perm) != allowed {
				t.Errorf("%s %s: got %v", role, perm, !allowed)
			}
		}
	}
	if Can("", PermView) || Can(RoleOwner, "made:up") || Can(RoleOwner, "") {
		t.Error("unknown roles and permissions must be refused")
	}
}

func TestCheckCode(t *testing.T) {
	for in, want := range map[string]bool{
		"123456": true, "123 456": true, "abcd-efgh-2345-6722": true,
		"": false, "12345": false, "1234567": false, "12345a": false, "১২৩৪৫৬": false, "ABCD-EFGH": false, "0BCD-EFGH-2345-6722": false,
	} {
		f, s := validate.Fields{}, in
		checkCode(f, &s, true)
		if (len(f) == 0) != want {
			t.Errorf("%q: %v", in, f)
		}
	}
	f, s := validate.Fields{}, "ABCDEFGH23456722"
	checkCode(f, &s, false)
	if len(f) == 0 {
		t.Error("recovery code accepted where only the app's code is allowed")
	}
}

func TestMatchStep(t *testing.T) {
	const secret = "JBSWY3DPEHPK3PXP"
	now := time.Unix(1_800_000_000, 0)
	for drift, want := range map[int]bool{0: true, -30: true, 30: true, -60: false, 60: false} {
		at := now.Add(time.Duration(drift) * time.Second)
		code, err := totp.GenerateCode(secret, at)
		if err != nil {
			t.Fatal(err)
		}
		step, ok, err := matchStep(secret, code, now)
		if err != nil || ok != want || (ok && step != at.Unix()/30) {
			t.Errorf("%d s: %v %d %v", drift, ok, step, err)
		}
	}
}

func TestLeavesNoOwner(t *testing.T) {
	owner := authdb.PlatformUser{Role: RoleOwner, Status: "active"}
	viewer, off := owner, owner
	viewer.Role, off.Status = RoleViewer, "disabled"
	for _, c := range []struct {
		before, after authdb.PlatformUser
		owners        int
		want          bool
	}{
		{owner, viewer, 1, true}, {owner, off, 1, true}, {owner, viewer, 2, false}, {owner, off, 2, false},
		{owner, owner, 1, false}, {viewer, owner, 1, false}, {off, owner, 1, false}, {viewer, off, 1, false},
	} {
		if got := leavesNoOwner(c.before, c.after, c.owners); got != c.want {
			t.Errorf("%+v → %+v with %d owners: got %v", c.before, c.after, c.owners, got)
		}
	}
}
