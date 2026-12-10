package supervise

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"holocron/internal/config"
	"holocron/internal/ffmpeg"
	"holocron/internal/logx"
	"holocron/internal/relay"
)

const (
	ownCamUser = "frontuser-fake"
	ownCamPass = "frontpass-OWN-NOT-A-SECRET-31"
)

// ownCreds gives the camera "Front" its own login and every other camera the shared one.
type ownCreds struct{}

func (ownCreds) CameraCredential(c config.Camera) (string, string, error) {
	if c.Name == "Front" {
		return ownCamUser, ownCamPass, nil
	}
	return fakeCamUser, fakeCamPass, nil
}

// echoStarter is the fake starter whose recorders echo their input URL on stderr, as ffmpeg does
// when a camera refuses it.
type echoStarter struct {
	*fakeStarter
	url string
}

func (e echoStarter) Start(c ffmpeg.StartConfig) (ffmpeg.Process, error) {
	if c.Stderr != nil {
		fmt.Fprintf(c.Stderr, "[rtsp] %s: 401 Unauthorized (password %s)\n", e.url, ownCamPass)
	}
	return e.fakeStarter.Start(c)
}

// A camera's own login reaches its relay source and its direct input, and neither its user name
// nor its password reaches the log, the child's output log or status.json. The camera name carries
// the password so that status.json would hold it unmasked.
func TestSupervisorCameraOwnLogin(t *testing.T) {
	cams := []config.Camera{
		{Name: "Front", IP: "192.0.2.10", Quality: "stream1", Record: true},
		{Name: "Back", IP: "192.0.2.11", Quality: "stream1", Record: true},
		{Name: "Gate " + ownCamPass, IP: "192.0.2.12", Quality: "stream1"},
	}
	r := newSRig(t, cams, nil)
	r.deps.Credentials = ownCreds{}
	r.api.setReady(relay.NewReadySet(nil)) // the recorders end up on the direct input
	url := "rtsp://" + ownCamUser + ":" + ownCamPass + "@192.0.2.10:554/stream1"
	r.deps.Starter = echoStarter{r.st, url}
	childLog := logx.NewMemorySink()
	clg, _ := logx.New(logx.Options{Config: logx.Config{Level: "trace"}, Getenv: func(string) string { return "" }, Sink: childLog, Redactor: logx.NewRedactor()})
	r.deps.ChildLog = func(component, _ string) *slog.Logger { return clg.For(component) }
	r.start()
	r.step(20 * time.Second)

	var env string
	for _, p := range r.st.started("relay") {
		env = strings.Join(p.cfg.Env, "\n")
	}
	for _, want := range []string{
		"MTX_PATHS_FRONT_SOURCE=rtsp://" + ownCamUser + ":" + ownCamPass + "@192.0.2.10/stream1",
		"MTX_PATHS_BACK_SOURCE=rtsp://" + fakeCamUser + ":" + fakeCamPass + "@192.0.2.11/stream1",
	} {
		if !strings.Contains(env, want) {
			t.Errorf("the relay environment lacks %q", want)
		}
	}
	ff := r.st.of("ffmpeg", "Front")
	if len(ff) == 0 {
		t.Fatalf("Front did not start\n%s", r.logText())
	}
	list := ff[0].cfg.Args[argIndex(ff[0].cfg.Args, "-i")+1]
	if body, err := os.ReadFile(list); err != nil || !strings.Contains(string(body), "rtsp://"+ownCamUser+":"+ownCamPass+"@192.0.2.10/stream1") {
		t.Fatalf("input list: %v %q", err, body)
	}
	if strings.Contains(strings.Join(ff[0].cfg.Args, " "), ownCamPass) {
		t.Error("the password is on the command line")
	}
	r.stop(StopRequested)

	status, err := os.ReadFile(filepath.Join(r.root, "_state", "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	out := childLog.String()
	for name, text := range map[string]string{"log": r.logText(), "child output": out, "status.json": string(status)} {
		for _, secret := range []string{ownCamPass, ownCamUser} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %q:\n%s", name, secret, text)
			}
		}
	}
	// positive controls: ffmpeg's line was captured and masked, the masked name was written, and
	// the documents as built did hold the password
	if !strings.Contains(out, "401 Unauthorized (password ***)") {
		t.Errorf("no masked stderr line in the child output:\n%s", out)
	}
	if !strings.Contains(string(status), `"Name": "Gate ***"`) {
		t.Errorf("the masked name is missing from status.json:\n%s", status)
	}
	r.mu.Lock()
	unmasked := strings.Contains(string(r.raw[len(r.raw)-1]), ownCamPass)
	r.mu.Unlock()
	if !unmasked {
		t.Error("control: the built document does not hold the password")
	}
}
