package web

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"holocron/internal/alerts"
)

type recordedAlerts struct {
	mu  sync.Mutex
	evs []alerts.Event
}

func (r *recordedAlerts) Raise(ev alerts.Event) {
	r.mu.Lock()
	r.evs = append(r.evs, ev)
	r.mu.Unlock()
}
func (r *recordedAlerts) all() []alerts.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]alerts.Event(nil), r.evs...)
}

func TestLockoutRaisesOneAlertPerEpisode(t *testing.T) {
	rec := &recordedAlerts{}
	rig := newTLSRig(t, nil)
	rig.auth.alerts = rec
	from := func(i int) string { return fmt.Sprintf("192.168.3.%d:1", i+1) }
	for i := 0; i < 4; i++ {
		rig.loginFrom(from(i), testUser, "wrong password number "+fmt.Sprint(i))
	}
	if got := rec.all(); len(got) != 0 {
		t.Fatalf("alerts before the lockout: %v", got)
	}
	rig.loginFrom(from(4), testUser, "wrong password number 5")
	got := rec.all()
	if len(got) != 1 || got[0].ID != alerts.IDSignInLockout || got[0].Severity != alerts.Warning || !strings.Contains(got[0].Message, testUser) || !strings.Contains(got[0].Message, "192.168.3.5") {
		t.Fatalf("lockout alert: %+v", got)
	}
	// Further failures of the same episode, after the delay, raise nothing more.
	for i := 0; i < 3; i++ {
		rig.clock.advance(time.Hour) // past any delay, short of the 24 h that forget a name
		rig.loginFrom(from(10+i), testUser, "wrong again "+fmt.Sprint(i))
	}
	if n := len(rec.all()); n != 1 {
		t.Fatalf("%d alerts for one episode", n)
	}
	for _, e := range rec.all() {
		if strings.Contains(e.Title+e.Message, "wrong") {
			t.Errorf("a password in the alert: %+v", e)
		}
	}
}

func TestAdminAccountAlert(t *testing.T) {
	rec := &recordedAlerts{}
	logs := newWebLogs("trace")
	rig := newTLSRigLogx(t, logs, func(c *Config) { c.TLSReadOnly = boolPtr(false) }, withAdmin(&fakeTools{}), withAlerts(rec))
	rig.auth.alerts = rec
	a := &adminRig{tlsRig: rig, logs: logs, cookie: rig.loginAs(t, testUser, testPassword)}
	call := func(path, body string) {
		t.Helper()
		if r := a.call("POST", path, body); r.Code != 200 {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body.String())
		}
	}
	call("/api/admin/users/add", `{"username":"bob","password":"`+viewerPassword+`","role":"viewer"}`)
	call("/api/admin/users/role", `{"username":"bob","role":"admin"}`)
	call("/api/admin/users/add", `{"username":"carol","password":"`+viewerPassword+`"}`)
	got := rec.all()
	if len(got) != 3 || !strings.Contains(got[0].Title, "viewer") {
		t.Fatalf("alerts (a viewer account, a promotion, an admin account): %+v", got)
	}
	for i, name := range []string{"bob", "bob", "carol"} {
		e := got[i]
		if e.ID != alerts.IDAccountChanged || !strings.Contains(e.Message, name) || !strings.Contains(e.Message, testUser) || !strings.Contains(e.Message, "192.168.") {
			t.Errorf("alert %d: %+v", i, e)
		}
		if strings.Contains(e.Title+e.Message, viewerPassword) {
			t.Errorf("a password in the alert: %+v", e)
		}
	}
}
