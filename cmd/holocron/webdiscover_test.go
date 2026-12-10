package main

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"holocron/internal/app"
	"holocron/internal/config"
	"holocron/internal/discover"
	"holocron/internal/osx"
	"holocron/internal/web"
)

// The web role's scan is cam discover's (same states, nothing written), its writes go the way of
// --apply and --save-macs, and a camera edited since the scan is left alone.
func TestWebDiscoverScanAndApply(t *testing.T) {
	r := newRig(t)
	os.WriteFile(r.cameras(), []byte(discoverCams), 0o644)
	l := newLab(t)
	delete(l.routes, "192.168.1.1:554")
	l.routes["192.168.1.2:554"] = l.routes["192.168.1.5:554"]
	r.useLab(l, neighbours("192.168.1.2", mac("07"), "192.168.1.5", mac("02")), 200*time.Millisecond, 8)
	plat := osx.Current()
	paths, cfg, _, err := app.Resolve(r.root, r.cfg, plat)
	if err != nil {
		t.Fatal(err)
	}
	lg, _ := app.NewLogger(app.LogOptions{Paths: paths, Config: cfg, Getenv: func(string) string { return "" }})
	t.Cleanup(func() { lg.Close() })
	e := &env{opts: app.Options{Root: r.root, ConfigPath: r.cfg, Platform: plat, Getenv: func(string) string { return "" }}, paths: paths, cfg: cfg, lg: lg,
		out: io.Discard, errw: io.Discard, inspector: r.inspector(), dial: func(string) (ctl, error) { return r.ctl, nil }, discover: r.discover}
	w := newWebAdmin(e)
	ctx := context.Background()
	before, _ := os.ReadFile(r.cameras())
	rep, err := w.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(r.cameras()); string(after) != string(before) {
		t.Error("the scan wrote the camera list")
	}
	if len(rep.Cameras) != 2 || rep.Cameras[1].State != "moved" || rep.Cameras[1].Found != "192.168.1.5" {
		t.Fatalf("cameras: %+v", rep.Cameras)
	}
	var suggested []string
	for _, d := range rep.Devices {
		if d.State == "new" {
			suggested = append(suggested, d.Suggested)
		}
	}
	if strings.Join(suggested, ",") != "Camera 2" {
		t.Errorf("suggested names: %v", suggested)
	}
	moved := discover.Change{Camera: "Back", Field: "IP", From: "192.168.1.4", To: "192.168.1.5"}
	stale := discover.Change{Camera: "Back", Field: "IP", From: "192.168.1.9", To: "192.168.1.8"}
	taken := discover.Change{Camera: "Back", Field: "IP", From: "192.168.1.4", To: "192.168.1.1"}
	done, _, err := w.ApplyDiscovered(ctx, []discover.Change{stale, taken, moved})
	if err != nil || done[0].Applied || done[1].Applied || !done[2].Applied || !strings.Contains(done[0].Error, "scan again") {
		t.Fatalf("apply: %v %+v", err, done)
	}
	c, _ := config.LoadCameras(r.cameras())
	if c.List[1].IP != "192.168.1.5" || c.List[0].IP != "192.168.1.1" {
		t.Errorf("after fix: %+v", c.List)
	}
	// a camera added from a scan result keeps the device's MAC; an existing row's is not replaced
	rows := []web.CameraPut{
		{OriginalName: "Front", Name: "Front", IP: "192.168.1.1", Record: true, MAC: mac("99")},
		{OriginalName: "Back", Name: "Back", IP: "192.168.1.5", Record: true},
		{Name: "Camera 2", IP: "192.168.1.2", Quality: "stream1", MAC: mac("07")},
	}
	if _, invalid, err := (webSettings{e: e}).PutCameras(ctx, r.cameras(), rows); err != nil || len(invalid) > 0 {
		t.Fatalf("put: %v %v", err, invalid)
	}
	c, _ = config.LoadCameras(r.cameras())
	if c.List[0].MAC != "" || c.List[1].MAC != mac("02") || c.List[2].MAC != mac("07") {
		t.Errorf("MACs: %+v", c.List)
	}
}
