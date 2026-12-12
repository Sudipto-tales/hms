package notify

import (
	"context"
	"errors"
	"testing"
)

// Live, a hospital's SMTP settings must not reach our own network: Redis, Postgres, the cloud's metadata address.
func TestSMTPRefusesPrivateAddresses(t *testing.T) {
	p := &Providers{}
	for _, host := range []string{"127.0.0.1", "localhost", "10.0.0.5", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1"} {
		_, err := p.smtp(context.Background(), map[string]string{"host": host, "port": "25", "from_email": "a@b.com"}, Outgoing{To: "c@d.com"})
		if !errors.Is(err, errPrivate) {
			t.Error(host, err)
		}
	}
}

func TestFill(t *testing.T) {
	out, vars := fill("Hi {{ name }}, {{time}} with {{name}}", map[string]string{"name": "Ravi", "time": "9"})
	if out != "Hi Ravi, 9 with Ravi" || len(vars) != 3 || vars[1] != (Var{"time", "9"}) {
		t.Error(out, vars)
	}
	if _, vars := fill("Hi {{name}}", nil); vars != nil {
		t.Error("missing data passed")
	}
}
