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

// Alert 142 is opt-in: off, a session used from a new network raises nothing; on, it raises one
// per network class, never ends the session, and a repeat from the same network raises none.
func TestNewNetworkAlert(t *testing.T) {
	run := func(on bool) []alerts.Event {
		rec := &recordedAlerts{}
		rig := newTLSRig(t, func(c *Config) { c.RemoteHost = remoteName })
		rig.auth.alerts = rec
		rig.auth.alertNewNetwork = on
		c := sessionCookieOf(rig.loginFrom("192.168.1.50:40000", testUser, testPassword))
		if c == nil {
			t.Fatal("no cookie")
		}
		for _, peer := range []string{"192.168.1.50:40000", "100.101.102.103:40000", "100.101.102.103:40001", "100.101.102.104:40000", "203.0.113.9:40000"} {
			host := ""
			if !strings.HasPrefix(peer, "192.168.") && !strings.HasPrefix(peer, "100.") {
				host = remoteName
			}
			if rec := rig.do(tlsReq{path: "/api/live", host: host, remote: peer, cookie: c.Value}); rec.Code != 200 {
				t.Fatalf("GET from %s = %d, the session must stay valid", peer, rec.Code)
			}
		}
		return rec.all()
	}
	if got := run(false); len(got) != 0 {
		t.Fatalf("alerts while off: %+v", got)
	}
	got := run(true)
	if len(got) != 2 {
		t.Fatalf("%d alerts, want 2 (tailnet once, remote once): %+v", len(got), got)
	}
	for i, want := range []string{"100.101.102.103", "203.0.113.9"} {
		e := got[i]
		if e.ID != alerts.IDNewNetwork || e.Severity != alerts.Warning || !strings.Contains(e.Message, want) || !strings.Contains(e.Message, testUser) || !strings.Contains(e.Message, "192.168.1.50") {
			t.Errorf("alert %d: %+v", i, e)
		}
	}
	if !strings.Contains(got[0].Message, "tailnet") || !strings.Contains(got[1].Message, "remote") {
		t.Errorf("network classes missing: %+v", got)
	}
}
