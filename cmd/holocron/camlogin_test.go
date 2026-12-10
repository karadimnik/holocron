package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ownUser = "own-user-LEAK-77"
	ownPass = "own-pass-LEAK-91"
)

// assertNoLoginLeak scans the outputs, holocron.log and every file of the rig (the store holds
// ciphertext) for a camera's own login; positive control: a planted copy is found.
func (r *rig) assertNoLoginLeak(outputs []string) {
	r.t.Helper()
	for _, s := range []string{ownUser, ownPass} {
		for _, text := range append([]string{r.log()}, outputs...) {
			if strings.Contains(text, s) {
				r.t.Errorf("%q leaked: %.300s", s, text)
			}
		}
		if hits := r.leaks(s); len(hits) > 0 {
			r.t.Errorf("%q is in %v", s, hits)
		}
	}
	os.MkdirAll(filepath.Join(r.root, "_logs"), 0o755)
	os.WriteFile(filepath.Join(r.root, "_logs", "planted.log"), []byte("x "+ownPass+" y"), 0o644)
	if hits := r.leaks(ownPass); len(hits) != 1 {
		r.t.Errorf("the positive control found %v", hits)
	}
}

func TestCamOwnLogin(t *testing.T) {
	r := newRig(t)
	r.logSpec = "trace"
	r.useFileSecrets()
	var outputs []string
	run := func(wantCode int, args ...string) string {
		t.Helper()
		out, errw, code := r.run(args...)
		outputs = append(outputs, out, errw)
		if code != wantCode {
			t.Fatalf("%v: exit %d %q %q", args, code, out, errw)
		}
		return out + errw
	}
	has := func(text string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(text, w) {
				t.Errorf("%q lacks %q", text, w)
			}
		}
	}

	has(run(0, "cam", "show", "Front"), "login: shared")

	r.stdin = ownUser + "\n"
	run(2, "cam", "set", "Front", "--login") // no password line
	run(2, "cam", "set", "Front", "--login", "--shared-login")
	run(1, "cam", "set", "Nobody", "--login")
	has(run(0, "cam", "show", "Front"), "login: shared")

	r.stdin = ownUser + "\r\n" + ownPass + "\r\n"
	has(run(0, "cam", "set", "Front", "--login"), "Front: login own (stored as camera.front.user and camera.front.password)", "applies at the next start")
	has(run(0, "cam", "show", "Front"), "login: own")
	var rows []camRow
	if err := json.Unmarshal([]byte(run(0, "--json", "cam", "list")), &rows); err != nil || rows[0].Login != "own" || rows[1].Login != "shared" {
		t.Errorf("cam list --json: %v %+v", err, rows)
	}
	has(run(0, "doctor", "--setup-only"), "own login: Front; the other cameras use the shared one")

	// a rename takes the login along; secret set of one of its names says when it applies
	run(0, "cam", "set", "Front", "--name", "Gate")
	has(run(0, "secret", "list"), "camera.gate.user", "camera.gate.password")
	if out := run(0, "secret", "list"); strings.Contains(out, "camera.front.") {
		t.Errorf("the old names are left: %q", out)
	}
	r.stdin = ownPass + "\n"
	has(run(0, "secret", "set", "camera.gate.password"), "applies at the next start")
	r.running()
	r.stdin = ownUser + "\n" + ownPass + "\n"
	has(run(0, "cam", "set", "Gate", "--login"), "Gate: login own")
	has(run(0, "cam", "set", "Gate", "--shared-login"), "Gate: login shared", "Restart needed")
	r.stopped()

	// half of a login, and one stored for no camera, are warnings
	r.stdin = ownPass + "\n"
	run(0, "secret", "set", "camera.gate.password")
	run(0, "secret", "set", "camera.gone.password")
	has(run(0, "doctor", "--setup-only"), "Gate has only half of its own login stored", "camera.gone.password is stored for no camera")
	has(run(0, "cam", "show", "Gate"), "login: shared (only one of camera.gate.user and camera.gate.password is stored")

	r.stdin = ownUser + "\n" + ownPass + "\n"
	run(0, "cam", "set", "Gate", "--login")
	has(run(0, "cam", "remove", "Gate"), "removed Gate's own login from the secrets store")
	if out := run(0, "secret", "list"); strings.Contains(out, "camera.gate.") {
		t.Errorf("a removed camera's login is left: %q", out)
	}
	if b, _ := os.ReadFile(r.cameras()); strings.Contains(string(b), "Gate") {
		t.Errorf("not removed: %s", b)
	}
	r.assertNoLoginLeak(outputs)
}

// The Settings page: logins are written through the same code, never read back.
func TestWebCameraOwnLogin(t *testing.T) {
	r := newRig(t)
	r.useFileSecrets()
	r.running()
	a := &answers{t: t, base: serveAdmin(t, r)}
	logins := func(body map[string]any) (out []string) {
		for _, c := range body["cameras"].([]any) {
			s, _ := c.(map[string]any)["login"].(string)
			out = append(out, s)
		}
		return out
	}
	put := func(front string) (int, map[string]any) {
		return a.do("PUT", "/api/cameras", `{"cameras":[{"originalName":"Front","name":"Front","ip":"192.0.2.10","quality":"stream1","record":true`+front+
			`},{"originalName":"Back","name":"Back","ip":"192.0.2.11","quality":"stream1","record":false}]}`)
	}
	code, body := a.do("GET", "/api/cameras", "")
	if code != 200 || strings.Join(logins(body), ",") != "shared,shared" {
		t.Fatalf("%d %v", code, body)
	}
	code, body = put(`,"loginUser":"` + ownUser + `"`)
	if code != 422 || !strings.Contains(a.bodies[len(a.bodies)-1], `"field":"login"`) {
		t.Fatalf("half a login: %d %v", code, body)
	}
	code, body = put(`,"loginUser":"` + ownUser + `","loginPassword":"` + ownPass + `"`)
	msg, _ := body["message"].(string)
	if code != 200 || strings.Join(logins(body), ",") != "own,shared" || !strings.Contains(msg, "Restart needed") {
		t.Fatalf("%d %v", code, body)
	}
	if _, body = a.do("GET", "/api/cameras", ""); strings.Join(logins(body), ",") != "own,shared" {
		t.Fatalf("%v", body)
	}
	code, body = put(`,"loginClear":true`)
	if code != 200 || strings.Join(logins(body), ",") != "shared,shared" {
		t.Fatalf("%d %v", code, body)
	}
	put(`,"loginUser":"` + ownUser + `","loginPassword":"` + ownPass + `"`)
	r.assertNoLoginLeak(a.bodies)
}
