package web

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

// One viewer cannot take every live slot, and a login can end only its own live session (an admin
// may end any).
func TestLiveSlotsPerLoginAndOwnerCheckedDelete(t *testing.T) {
	up := newFakeUpstream(t)
	var cams []liveCam
	for i := 0; i < 4; i++ {
		cams = append(cams, liveCam{Name: fmt.Sprintf("Cam %d", i), SubPath: fmt.Sprintf("c%dsub", i), MainPath: fmt.Sprintf("c%dmain", i), Sub: true, Main: true, Alive: true})
	}
	live := newLiveRig(t, liveOpts{enabled: true, alive: true, cams: cams, address: up.address(), secret: testSecret})
	rig := newTLSRig(t, func(c *Config) { c.ScriptDir = live.dir; c.StatusFile = filepath.Join(live.dir, "status.json") })
	rig.addViewer(t)
	bob := rig.loginAs(t, viewerUser, viewerPassword)
	anna := rig.loginAs(t, testUser, testPassword)
	whep := func(cookie, cam string) *httptest.ResponseRecorder {
		return rig.do(tlsReq{method: "POST", path: "/api/live/" + url.PathEscape(cam) + "/whep?stream=sub", cookie: cookie,
			headers: map[string]string{"Content-Type": "application/sdp"}, body: testOffer})
	}

	annaFirst := whep(anna, "Cam 0")
	if annaFirst.Code != 201 {
		t.Fatalf("anna's first session: %d", annaFirst.Code)
	}
	took := 0
	var bobPath string
	for i := 0; i < 30; i++ {
		if rec := whep(bob, fmt.Sprintf("Cam %d", i%4)); rec.Code == 201 {
			took++
			bobPath = rec.Header().Get("Location")
		}
	}
	if took != liveMaxSessionsPerLogin {
		t.Errorf("bob opened %d sessions, want the per-login cap %d", took, liveMaxSessionsPerLogin)
	}
	for i := 0; i < 4; i++ {
		if rec := whep(anna, fmt.Sprintf("Cam %d", i)); rec.Code != 201 {
			t.Errorf("anna on Cam %d after bob hit his cap: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// Bob cannot end anna's session; anna (an admin) ends her own and may end bob's, which frees his slot.
	annaPath := annaFirst.Header().Get("Location")
	if del := rig.do(tlsReq{method: "DELETE", path: annaPath, cookie: bob}); del.Code != 404 {
		t.Errorf("bob deleting anna's session: %d, want 404", del.Code)
	}
	if del := rig.do(tlsReq{method: "DELETE", path: annaPath, cookie: anna}); del.Code != 204 {
		t.Errorf("anna deleting her own session: %d, want 204", del.Code)
	}
	if rec := whep(bob, "Cam 0"); rec.Code != 429 {
		t.Errorf("bob at his cap: %d, want 429", rec.Code)
	}
	if del := rig.do(tlsReq{method: "DELETE", path: bobPath, cookie: anna}); del.Code != 204 {
		t.Errorf("admin deleting bob's session: %d, want 204", del.Code)
	}
	if rec := whep(bob, "Cam 0"); rec.Code != 201 {
		t.Errorf("bob after a slot freed: %d, want 201", rec.Code)
	}
}
