package web

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// A session cookie that is used from another address leaves one auth.log line per new address,
// the session stays valid (log only), and the sessions report says where it was opened.
func TestSessionFromNewAddressIsLoggedOnce(t *testing.T) {
	// Remote access is on, so the public address is served (PR 19 refuses a public client otherwise).
	rig := newTLSRig(t, func(c *Config) { c.RemoteHost = remoteName })
	login := rig.loginFrom("192.168.1.50:40000", testUser, testPassword)
	c := sessionCookieOf(login)
	if c == nil {
		t.Fatal("no cookie")
	}
	peers := []string{"192.168.1.50:40000", "192.168.1.99:40000", "100.101.102.103:40000", "203.0.113.9:40000", "192.168.1.99:40001", "192.168.1.50:40002"}
	var last SessionsReport
	for _, peer := range peers {
		host := ""
		if !strings.HasPrefix(peer, "192.168.") {
			host = remoteName // a client outside the home network arrives by the remote name
		}
		if rec := rig.do(tlsReq{path: "/api/live", host: host, remote: peer, cookie: c.Value}); rec.Code != 200 {
			t.Fatalf("GET /api/live from %s = %d, the session must stay valid", peer, rec.Code)
		}
	}
	rep := rig.do(tlsReq{path: "/api/admin/sessions", remote: "192.168.1.50:40000", cookie: c.Value})
	if err := json.Unmarshal(rep.Body.Bytes(), &last); err != nil || len(last.SignedIn) != 1 {
		t.Fatalf("sessions report: %v %s", err, rep.Body.String())
	}
	if row := last.SignedIn[0]; row.SignedFrom != "192.168.1.50" || row.SignedNet != netLAN {
		t.Errorf("signed in from %q (%s), want 192.168.1.50 (lan)", row.SignedFrom, row.SignedNet)
	}
	log := string(mustRead(t, filepath.Join(rig.cfg.AuthDir, "auth.log")))
	for _, ip := range []string{"192.168.1.99", "100.101.102.103", "203.0.113.9"} {
		if n := strings.Count(log, "ip="+ip+" event=session result=new-address"); n != 1 {
			t.Errorf("%s: %d new-address lines, want 1\n%s", ip, n, log)
		}
	}
	if n := strings.Count(log, "event=session"); n != 3 {
		t.Errorf("%d session lines, want 3 (the sign-in address is not new)\n%s", n, log)
	}
	if strings.Contains(log, c.Value) {
		t.Error("auth.log holds the cookie")
	}
}

// The addresses remembered per session are bounded.
func TestSessionAddressMemoryIsBounded(t *testing.T) {
	var s seenAddrs
	for i := 0; i < 3*maxAddrsPerSession; i++ {
		s.isNew("h", "10.0.0."+string(rune('a'+i%26))+string(rune('a'+i/26)), "")
	}
	if n := len(s.m["h"]); n > maxAddrsPerSession+1 {
		t.Errorf("%d addresses kept, want at most %d", n, maxAddrsPerSession+1)
	}
}
