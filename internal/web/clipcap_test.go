package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// codeWriter is a ResponseWriter that never blocks and keeps the status code, so a clip that
// streams ("started") can be told from one answered with 429.
type codeWriter struct {
	mu     sync.Mutex
	header http.Header
	code   int
	wrote  chan struct{} // receives once a body byte was written
	done   chan struct{} // closed when the handler returned
}

func (w *codeWriter) Header() http.Header { return w.header }
func (w *codeWriter) WriteHeader(c int)   { w.mu.Lock(); w.code = c; w.mu.Unlock() }
func (w *codeWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.code == 0 {
		w.code = http.StatusOK
	}
	w.mu.Unlock()
	select {
	case w.wrote <- struct{}{}:
	default:
	}
	return len(p), nil
}
func (w *codeWriter) status() int { w.mu.Lock(); defer w.mu.Unlock(); return w.code }

// TestViewerClipFanOutIsCapped is the former scout experiment TestScoutViewerClipFanOut: one
// viewer fires 40 concurrent GET /api/clip against a fake ffmpeg that prints a header and then
// sleeps. Without a cap all 40 ffmpeg processes live at once; with it only maxClipsPerUser do and
// the rest are answered 429 with Retry-After.
func TestViewerClipFanOutIsCapped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake ffmpeg is a shell script")
	}
	rig := newTLSRig(t, nil) // default: view-only listener
	rig.addViewer(t)
	viewer := rig.loginAs(t, viewerUser, viewerPassword)
	root := rig.cfg.ArchiveRoot
	if err := os.MkdirAll(filepath.Join(root, "Workshop"), 0o700); err != nil {
		t.Fatal(err)
	}
	segment := addSegment(t, root, "Workshop", "20261013_120000+0300", 900, 1024)
	pidFile := filepath.Join(t.TempDir(), "pids")
	fake := filepath.Join(t.TempDir(), "fake-ffmpeg")
	script := "#!/bin/sh\necho $$ >> " + pidFile + "\nprintf 'head'\nwhile true; do sleep 1; done\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"FfmpegPath": fake})
	if err := os.WriteFile(rig.cfg.RecorderConfigFile(), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	const n = 40
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	writers := make([]*codeWriter, n)
	for i := range writers {
		req := httptest.NewRequest("GET", "https://"+lanHost+"/api/clip?camera=Workshop&segment="+url.QueryEscape(segment), nil).WithContext(ctx)
		req.Host = lanHost
		req.RemoteAddr = "192.168.1.77:40000"
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: viewer})
		w := &codeWriter{header: http.Header{}, wrote: make(chan struct{}, 1), done: make(chan struct{})}
		writers[i] = w
		wg.Add(1)
		go func() { defer wg.Done(); defer close(w.done); rig.handler.ServeHTTP(w, req) }()
	}

	streaming, refused := 0, 0
	for _, w := range writers {
		select {
		case <-w.done: // the handler returned at once: refused
		case <-w.wrote: // a body byte: streaming, or the body of a 429 (the status says which)
			time.Sleep(10 * time.Millisecond)
		case <-time.After(15 * time.Second):
			t.Fatal("a clip request neither streamed nor was refused")
		}
		if w.status() == http.StatusTooManyRequests {
			if w.header.Get("Retry-After") == "" {
				t.Error("a 429 for a clip carries no Retry-After")
			}
			refused++
		} else {
			streaming++
		}
	}
	if streaming != maxClipsPerUser || refused != n-maxClipsPerUser {
		t.Errorf("%d streaming and %d refused, want %d and %d", streaming, refused, maxClipsPerUser, n-maxClipsPerUser)
	}
	data, _ := os.ReadFile(pidFile)
	pids := strings.Fields(string(data))
	if len(pids) > maxClipsPerUser {
		t.Errorf("%d ffmpeg processes were started, want at most %d", len(pids), maxClipsPerUser)
	}

	cancel()
	wg.Wait()
	deadline := time.Now().Add(15 * time.Second)
	for _, p := range pids {
		pid, _ := strconv.Atoi(p)
		for processAlive(pid) {
			if time.Now().After(deadline) {
				t.Fatalf("fake ffmpeg %d outlived the test", pid)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func TestAcquireClipCapsTotalAndPerUser(t *testing.T) {
	api := &API{}
	var releases []func()
	take := func(user string) bool {
		release, ok := api.acquireClip(user)
		if ok {
			releases = append(releases, release)
		}
		return ok
	}
	if !take("alice") || !take("alice") {
		t.Fatal("a login should get maxClipsPerUser slots")
	}
	if take("alice") {
		t.Fatal("a third slot for one login was granted")
	}
	if !take("bob") {
		t.Fatal("another login should still get a slot while the total is not reached")
	}
	if take("carol") {
		t.Fatal("a slot past the total cap was granted")
	}
	releases[0]()
	if !take("carol") {
		t.Fatal("a released slot was not given back")
	}
	for _, r := range releases[1:] {
		r()
	}
	if api.clipsTotal != 0 || len(api.clipsByUser) != 0 {
		t.Fatalf("counts leaked: total %d, per login %v", api.clipsTotal, api.clipsByUser)
	}
}
