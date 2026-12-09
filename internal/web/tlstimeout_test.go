package web

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// A request body sent too slowly is cut off; a response that takes longer than the read timeout
// is not, over HTTP/1.1 and HTTP/2.
func TestTLSServerCutsSlowRequestsButNotLongResponses(t *testing.T) {
	rig := newTLSRig(t, nil)
	bodyErr := make(chan error, 1)
	const readTimeout = 500 * time.Millisecond
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		bodyErr <- err
	})
	mux.HandleFunc("GET /download", func(w http.ResponseWriter, r *http.Request) {
		for range 6 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(readTimeout / 3):
			}
			_, _ = w.Write([]byte("x"))
			w.(http.Flusher).Flush()
		}
	})
	server := newTLSServer(mux, serverTLSConfig(rig.certs), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if server.ReadHeaderTimeout <= 0 || server.ReadTimeout != tlsReadTimeout || server.IdleTimeout <= 0 || server.WriteTimeout != 0 {
		t.Fatalf("timeouts: header %v read %v idle %v write %v", server.ReadHeaderTimeout, server.ReadTimeout, server.IdleTimeout, server.WriteTimeout)
	}
	server.ReadTimeout = readTimeout
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener")
	}
	go server.ServeTLS(ln, "", "")
	defer server.Close()

	ca, _, _ := rig.mgr.EnsureCA()
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	for _, h2 := range []bool{false, true} {
		transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, ForceAttemptHTTP2: h2}
		client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
		base := "https://" + ln.Addr().String()

		resp, err := client.Get(base + "/download")
		if err != nil {
			t.Fatalf("h2=%v download: %v", h2, err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(got) != "xxxxxx" || (resp.ProtoMajor == 2) != h2 {
			t.Errorf("h2=%v: a long download was cut: %q %v %s", h2, got, err, resp.Proto)
		}

		pr, pw := io.Pipe()
		go func() { _, _ = pw.Write([]byte("half a body")) }() // and then nothing more
		done := make(chan struct{})
		go func() {
			defer close(done)
			if resp, err := client.Post(base+"/upload", "text/plain", pr); err == nil {
				resp.Body.Close()
			}
		}()
		select {
		case err := <-bodyErr:
			if err == nil {
				t.Errorf("h2=%v: the unfinished body ended without an error", h2)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("h2=%v: the server still waits for a stalled body", h2)
		}
		pw.CloseWithError(io.ErrUnexpectedEOF)
		<-done
		transport.CloseIdleConnections()
	}
}
