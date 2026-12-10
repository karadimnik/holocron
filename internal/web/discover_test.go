package web

import (
	"net/netip"
	"strings"
	"testing"

	"holocron/internal/discover"
	"holocron/internal/lan"
)

// The routes write only the changes of the kept scan report, each once; the page names no address.
func TestAdminDiscoverScanFixAndSaveMACs(t *testing.T) {
	a := newAdminRig(t)
	fix := func() int {
		return a.call("POST", "/api/admin/discover/fix", `{"camera":"Front Door"}`).Code
	}
	if code := fix(); code != 409 || len(a.tools.calls) != 0 {
		t.Fatalf("fix before a scan: %d %v", code, a.tools.calls)
	}
	if rec := a.call("POST", "/api/admin/discover", `{}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"to":"192.168.1.77"`) {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.call("POST", "/api/admin/discover/fix", `{"camera":"Garage"}`); rec.Code != 409 {
		t.Errorf("a camera that did not move: %d", rec.Code)
	}
	if rec := a.call("POST", "/api/admin/discover/fix", `{"camera":"Front Door","ip":"10.0.0.1"}`); rec.Code != 400 {
		t.Errorf("an address from the page: %d", rec.Code)
	}
	if first, again := fix(), fix(); first != 200 || again != 409 {
		t.Errorf("fix: %d then %d", first, again)
	}
	if rec := a.call("POST", "/api/admin/discover/macs", `{}`); rec.Code != 200 {
		t.Errorf("save MACs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.call("POST", "/api/admin/discover/macs", `{}`); rec.Code != 409 {
		t.Errorf("save MACs again: %d", rec.Code)
	}
	want := "scan,write Front Door IP 192.168.1.77,write Garage MAC aa:bb:cc:dd:ee:02,write Yard MAC aa:bb:cc:dd:ee:03"
	if got := strings.Join(a.tools.calls, ","); got != want {
		t.Errorf("calls %s", got)
	}
}

// One scan at a time, and a refusal to choose a network says why and what to run instead.
func TestAdminDiscoverOneAtATimeAndRefusal(t *testing.T) {
	a := newAdminRig(t)
	a.tools.scanning = make(chan struct{})
	first := make(chan int)
	other := a.as(a.cookie)
	go func() { first <- other.call("POST", "/api/admin/discover", `{}`).Code }()
	<-a.tools.scanning
	if rec := a.call("POST", "/api/admin/discover", `{}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "already running") {
		t.Errorf("a second scan: %d %s", rec.Code, rec.Body.String())
	}
	a.tools.scanning <- struct{}{}
	if code := <-first; code != 200 {
		t.Errorf("first scan: %d", code)
	}
	a.tools.scanning = nil
	a.tools.scanErr = &discover.Error{Msg: "no interface is on a private IPv4 LAN", Refused: true, Considered: []lan.Considered{{Name: "docker0", CIDR: netip.MustParsePrefix("172.17.0.0/16"), Reason: "virtual"}}}
	rec := a.call("POST", "/api/admin/discover", `{}`)
	for _, want := range []string{"no interface is on a private IPv4 LAN", "docker0", "holocron cam discover --subnet"} {
		if rec.Code != 409 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("refusal lacks %q: %d %s", want, rec.Code, rec.Body.String())
		}
	}
}

func TestAdminDiscoverIsAdminOnly(t *testing.T) {
	a := newAdminRig(t)
	if rec := a.call("POST", "/api/admin/users/add", `{"username":"`+viewerUser+`","password":"`+viewerPassword+`","role":"viewer"}`); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	viewer := a.as(a.loginAs(t, viewerUser, viewerPassword))
	for _, path := range []string{"/api/admin/discover", "/api/admin/discover/fix", "/api/admin/discover/macs"} {
		if rec := viewer.call("POST", path, `{}`); !isAdminRefusal(rec) {
			t.Errorf("%s for a viewer: %d", path, rec.Code)
		}
	}
	if len(a.tools.calls) != 0 {
		t.Errorf("calls %v", a.tools.calls)
	}
}
