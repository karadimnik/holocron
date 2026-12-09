package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"holocron/internal/web"
)

var webTable = []doctorCheck{
	{id: "web.process", group: "web", run: webProcess},
	{id: "web.listen", group: "web", run: webListen},
	{id: "web.http", group: "web", concurrent: true, run: webHTTP},
	{id: "web.tls", group: "web", concurrent: true, run: webTLS},
	{id: "web.users", group: "web", run: webUsers},
	{id: "web.remote", group: "web", run: webRemote},
	{id: "web.proxy", group: "web", run: webProxy},
	{id: "web.errors", group: "web", run: webErrors},
}

func init() { doctorTable = append(doctorTable, webTable...) }

// certWarnDays: below this the leaf certificate warns (the web role renews it at 30 days itself).
const certWarnDays = 30

func webOff(r *drun) []check {
	if r.e.cfg.Web.Enabled {
		return nil
	}
	return []check{mk(lvInfo, "web app", "off (web.enabled false): nothing to check")}
}

// tlsOff is the one line of the HTTPS checks when the listener is off (webTLS says it).
func tlsOff(r *drun) []check {
	if !r.e.cfg.Web.Enabled {
		return []check{}
	}
	if r.e.cfg.Web.TLSListen == "" {
		return []check{mk(lvInfo, "https", "the HTTPS listener is off (web.tlsListen is not set)")}
	}
	return nil
}

func webProcess(_ context.Context, r *drun) []check {
	if off := webOff(r); off != nil {
		return off
	}
	w := webStatus(r.e)
	if !w.Running {
		return []check{mk(lvFail, "web role", "not running (the host should run it beside the supervisor)").fix("holocron logs --component web --since 10m ; holocron restart --detach").startup()}
	}
	return []check{mk(lvOK, "web role", "running, pid %d", w.Pid)}
}

// webListen: a web.listen beyond loopback starts only with a token (CAMUI_TOKEN), and that
// listener speaks plain HTTP. Loopback: no line.
func webListen(_ context.Context, r *drun) []check {
	w := r.e.cfg.Web
	if !w.Enabled {
		return nil
	}
	loopback, err := web.ListenIsLoopback(w.Listen)
	if err != nil || loopback {
		return nil // a bad address is the web role's own refusal (web.process, web.http)
	}
	return []check{mk(lvWarn, "web listen", "web.listen %s is not loopback: it is served over plain HTTP with one shared token that has admin rights, so anyone who can watch the network can take it", w.Listen).fix("set web.listen to 127.0.0.1:8787 in %s and reach %s from other devices through the HTTPS login listener (web.tlsListen) ; holocron restart --detach", r.e.paths.Config, thisHost())}
}

// webHTTP: the loopback listener answers GET /api/status (loopback needs no login; no credential is
// sent) and says which control path the web app uses.
func webHTTP(ctx context.Context, r *drun) []check {
	if !r.e.cfg.Web.Enabled {
		return nil
	}
	u := "http://" + dialable(r.e.cfg.Web.Listen) + "/api/status"
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return []check{mk(lvFail, "web http", "%v", err).fix("correct web.listen in %s", r.e.paths.Config)}
	}
	var resp *http.Response
	if perr := r.probe(ctx, func() { resp, err = r.d.http.Do(req) }); perr != nil {
		err = perr
	}
	const fix = "holocron logs --component web --since 10m ; holocron restart --detach"
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return []check{mk(lvFail, "web http", "GET %s: %v", u, err).fix(fix).startup()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return []check{mk(lvFail, "web http", "GET %s answered HTTP %d", u, resp.StatusCode).fix(fix)}
	}
	var st struct {
		Controller string `json:"controller"`
	}
	json.Unmarshal(body, &st)
	return []check{mk(lvOK, "web http", "GET %s answered 200; control path %s", u, orDash(st.Controller)).data(map[string]any{"controller": st.Controller})}
}

// webTLS: the HTTPS listener completes a handshake and its server certificate is not near expiry.
func webTLS(ctx context.Context, r *drun) []check {
	if off := tlsOff(r); off != nil {
		return off
	}
	addr := dialable(r.e.cfg.Web.TLSListen)
	var chain []*x509.Certificate
	var err error
	if perr := r.probe(ctx, func() {
		var c net.Conn
		if c, err = r.dialTimeout(ctx, addr); err != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(probeTimeout))
		host, _, _ := net.SplitHostPort(addr)
		tc := tls.Client(c, &tls.Config{ServerName: host, InsecureSkipVerify: true}) // the certificate is read, not trusted
		if err = tc.HandshakeContext(ctx); err == nil {
			chain = tc.ConnectionState().PeerCertificates
		}
	}); perr != nil {
		err = perr
	}
	const logs = "holocron logs --component web --since 24h"
	switch {
	case err != nil:
		return []check{mk(lvFail, "https", "no TLS handshake on %s: %v", addr, err).fix("%s ; holocron restart --detach", logs).startup()}
	case len(chain) == 0:
		return []check{mk(lvFail, "https", "%s sent no certificate", addr).fix("%s", logs)}
	}
	leaf := chain[0]
	left := leaf.NotAfter.Sub(r.now)
	days := int(left.Hours() / 24)
	data := map[string]any{"notAfter": leaf.NotAfter, "daysLeft": days}
	var c check
	switch {
	case left <= 0:
		c = mk(lvFail, "https", "the server certificate of %s EXPIRED on %s", addr, leaf.NotAfter.Format("2006-01-02")).fix("restart the web role (it issues a new one at start) ; %s", logs)
	case days < certWarnDays:
		c = mk(lvWarn, "https", "the server certificate of %s expires in %d day(s) (%s); the web role should have renewed it", addr, days, leaf.NotAfter.Format("2006-01-02")).fix("%s ; restart the web role (it renews at start)", logs)
	default:
		c = mk(lvOK, "https", "%s answers TLS; server certificate valid %d more day(s) (until %s); the HTTPS listener is view-only unless the web role runs with -tls-readonly false", addr, days, leaf.NotAfter.Format("2006-01-02"))
	}
	return []check{c.data(data), caCheck(r, chain)}
}

// caCheck: the local CA the listener presents after its certificate (the one devices install):
// its fingerprint, that it signed the certificate, that it is not expired, and its file.
func caCheck(r *drun, chain []*x509.Certificate) check {
	const rotate = "holocron tls rotate --yes, restart the web role, then install the new CA on each device (holocron tls ca)"
	if len(chain) < 2 {
		return mk(lvWarn, "local CA", "the HTTPS listener presents no CA after its certificate").fix("holocron tls ca")
	}
	ca := chain[1]
	fp := fingerprintOf(ca.Raw)
	data := map[string]any{"fingerprint": fp, "notAfter": ca.NotAfter}
	switch {
	case chain[0].CheckSignatureFrom(ca) != nil:
		return mk(lvFail, "local CA", "the certificate is not signed by the CA it presents (SHA-256 %s)", fp).fix("%s", rotate).data(data)
	case r.now.After(ca.NotAfter):
		return mk(lvFail, "local CA", "SHA-256 %s EXPIRED on %s", fp, ca.NotAfter.Format("2006-01-02")).fix("%s", rotate).data(data)
	}
	file := "in the web app's default TLS folder (holocron tls ca names it)"
	if dir := r.e.cfg.Web.TLSDir; dir != "" {
		file = filepath.Join(dir, "ca.crt")
		if _, err := os.Stat(file); err != nil {
			return mk(lvWarn, "local CA", "SHA-256 %s, but %s: %v", fp, file, err).fix("holocron tls ca").data(data)
		}
	}
	data["file"] = file
	return mk(lvOK, "local CA", "SHA-256 %s, valid until %s, file %s", fp, ca.NotAfter.Format("2006-01-02"), file).data(data)
}

// fingerprintOf is the SHA-256 of a DER certificate in the colon form `holocron tls ca` prints.
func fingerprintOf(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = strings.ToUpper(hex.EncodeToString([]byte{b}))
	}
	return strings.Join(parts, ":")
}

func webUsers(_ context.Context, r *drun) []check {
	if !r.e.cfg.Web.Enabled || r.e.cfg.Web.TLSListen == "" {
		return nil
	}
	n, err := web.LoginUsers(r.e.cfg.Web.AuthDir)
	switch {
	case err != nil:
		return []check{mk(lvFail, "users", "the user file cannot be read: %v", err).fix("holocron user list")}
	case n == 0:
		return []check{mk(lvFail, "users", "no login user: the HTTPS listener lets nobody in").fix("holocron user add <name> (reads the password from standard input)")}
	}
	return []check{mk(lvOK, "users", "%d login user(s) (holocron user list)", n)}
}

// webErrors: ERROR records of the web role in the last hour.
func webErrors(_ context.Context, r *drun) []check {
	if !r.e.cfg.Web.Enabled {
		return nil
	}
	since := r.now.Add(-time.Hour)
	n, first := 0, ""
	for _, l := range r.logLines() {
		if l.Level == "ERROR" && strings.EqualFold(l.Component, "web") && !l.Time.Before(since) {
			if n == 0 {
				first = l.Text
			}
			n++
		}
	}
	if n > 0 {
		return []check{mk(lvWarn, "web errors", "%d ERROR record(s) of the web role in the last hour, the first: %s", n, first).fix("holocron logs --component web --level error --since 1h")}
	}
	return []check{mk(lvOK, "web errors", "no ERROR record of the web role in the last hour")}
}

// remoteFailWarn: this many refused remote sign-in attempts in 24 h warn.
const remoteFailWarn = 20

// webRemote: remote access (web.remoteHost). Off: no line. On: what it allows and its policy,
// and a warning for each thing that undermines it.
func webRemote(_ context.Context, r *drun) []check {
	w := r.e.cfg.Web
	if !w.Enabled || w.RemoteHost == "" {
		return nil
	}
	const docs = "docs/ui.md, section \"Reaching Holocron from outside the home network\""
	if w.TLSListen == "" {
		return []check{mk(lvWarn, "remote access", "web.remoteHost is %s but web.tlsListen is empty: remote access is served only by the HTTPS login listener", w.RemoteHost).fix("set web.tlsListen to "+thisHost()+"'s private IPv4:port in %s, or remove web.remoteHost ; see %s", r.e.paths.Config, docs)}
	}
	admins, viewers, err := web.UserRoles(w.AuthDir)
	if err != nil {
		return []check{mk(lvWarn, "remote access", "on for %s, but the user file cannot be read: %v", w.RemoteHost, err).fix("holocron user list")}
	}
	fails, ferr := web.ReadSignInFailures(w.AuthDir, r.now.Add(-24*time.Hour))
	data := map[string]any{"remoteHost": w.RemoteHost, "viewerOnly": true, "accounts": admins + viewers, "admins": admins, "viewers": viewers,
		"signInFailures24h": fails}
	out := []check{mk(lvInfo, "remote access", "on for %s: requests from public addresses are viewer-only; %d account(s) (%d admin, %d viewer); policy: %s", w.RemoteHost, admins+viewers, admins, viewers, web.RemotePolicy()).data(data)}
	out = append(out, remoteCertChecks(r, w.TLSDir, w.RemoteHost)...)
	if viewers == 0 {
		out = append(out, mk(lvWarn, "remote access", "no viewer account: only admins could sign in remotely, and they would be capped to viewer").fix("holocron user add NAME --role viewer (reads the password from standard input)"))
	}
	switch {
	case ferr != nil:
		out = append(out, mk(lvWarn, "remote access", "auth.log cannot be read: %v", ferr).fix("holocron logs --component web --since 24h"))
	case fails.Remote >= remoteFailWarn:
		var top []string
		for _, p := range fails.TopPeers {
			top = append(top, fmt.Sprintf("%s (%d)", p.Peer, p.Count))
		}
		out = append(out, mk(lvWarn, "remote access", "%d failed or locked remote sign-in attempt(s) in 24 h (LAN: %d, tailnet: %d); top peers: %s", fails.Remote, fails.LAN, fails.Tailnet, strings.Join(top, ", ")).fix("holocron logs --component web --since 24h ; use strong passwords (holocron user passwd NAME) ; to close remote access remove web.remoteHost and the router's port-forward"))
	}
	return out
}

// webProxy: the trusted proxy (web.trustedProxy). Off: no line. On: which address may name the real
// client, what the 24 h of refused sign-ins look like per class (auth.log holds the client the proxy
// named), and a warning for each thing that undermines it.
func webProxy(_ context.Context, r *drun) []check {
	w := r.e.cfg.Web
	if !w.Enabled || w.TrustedProxy == "" {
		return nil
	}
	const docs = "docs/ui.md, section \"Behind a reverse proxy or a tunnel\""
	if w.TLSListen == "" {
		return []check{mk(lvWarn, "trusted proxy", "web.trustedProxy is %s but web.tlsListen is empty: only the HTTPS login listener reads X-Forwarded-For", w.TrustedProxy).fix("set web.tlsListen to "+thisHost()+"'s private IPv4:port in %s, or holocron config set web.trustedProxy \"\" ; see %s", r.e.paths.Config, docs)}
	}
	data := map[string]any{"trustedProxy": w.TrustedProxy}
	detail := fmt.Sprintf("X-Forwarded-For is read only from connections that come from %s; every other peer's header is ignored. Visitors are labelled lan, tailnet or remote by the address the proxy names", w.TrustedProxy)
	if fails, err := web.ReadSignInFailures(w.AuthDir, r.now.Add(-24*time.Hour)); err == nil {
		data["signInFailures24h"] = fails
		detail += fmt.Sprintf("; refused sign-ins in 24 h: %d from home, %d from the tailnet, %d from the internet", fails.LAN, fails.Tailnet, fails.Remote)
	}
	out := []check{mk(lvInfo, "trusted proxy", "%s", detail).data(data)}
	if host, _, err := net.SplitHostPort(w.TLSListen); err == nil && host == w.TrustedProxy {
		out = append(out, mk(lvWarn, "trusted proxy", "web.trustedProxy %s is %s's own HTTPS listener address: every program on %s that connects to it is trusted to name any client", w.TrustedProxy, thisHost(), thisHost()).fix("give the proxy its own address (nginx: proxy_bind 127.0.0.2;) and holocron config set web.trustedProxy 127.0.0.2 ; see %s", docs))
	}
	return out
}

// remoteCertChecks: the remote CA (constrained to exactly the host, critical) and its leaf (names
// exactly the host, not near expiry), and that their keys are protected like the LAN CA key.
func remoteCertChecks(r *drun, tlsDir, host string) []check {
	const (
		name    = "remote certificate"
		restart = "holocron restart --detach (the web role issues it at start)"
		install = "holocron tls ca --remote, install it on each phone WHILE ON THE HOME NETWORK, then holocron restart --detach"
	)
	st, err := web.RemoteCertState(tlsDir, host)
	switch {
	case err != nil:
		return []check{mk(lvWarn, name, "the remote CA cannot be read: %v", err).fix("%s", install)}
	case !st.CAPresent:
		return []check{mk(lvWarn, name, "there is no remote CA for %s yet, so a phone outside the home network cannot trust the name", host).fix("%s", install)}
	case st.CAProblem != "":
		return []check{mk(lvWarn, name, "the remote CA %s cannot serve %s: %s; the web role replaces it at its next start and every phone must then install the new one", st.CAPath, host, st.CAProblem).fix("%s", install)}
	}
	data := map[string]any{"remoteHost": host, "file": st.CAPath, "fingerprint": st.Fingerprint, "notAfter": st.CANotAfter}
	out := []check{mk(lvInfo, name, "remote CA SHA-256 %s: only for %s (critical name constraint, path length 0), valid until %s, file %s; the phone must show this fingerprint when you install it", st.Fingerprint, host, st.CANotAfter.Format("2006-01-02"), st.CAPath).data(data)}
	left := st.LeafNotAfter.Sub(r.now)
	days := int(left.Hours() / 24)
	switch {
	case !st.LeafPresent:
		out = append(out, mk(lvWarn, name, "there is no server certificate for %s yet", host).fix("%s", restart))
	case !st.LeafSigned:
		out = append(out, mk(lvWarn, name, "the server certificate for %s is not signed by the remote CA", host).fix("%s", restart))
	case len(st.LeafNames) != 1 || st.LeafNames[0] != host:
		out = append(out, mk(lvWarn, name, "the server certificate names %s, not exactly %s", strings.Join(st.LeafNames, ", "), host).fix("%s", restart))
	case days < certWarnDays:
		out = append(out, mk(lvWarn, name, "the server certificate for %s expires in %d day(s) (%s); the web role should have renewed it", host, days, st.LeafNotAfter.Format("2006-01-02")).fix("%s", restart))
	default:
		out = append(out, mk(lvOK, name, "the server certificate names exactly %s, valid %d more day(s) (until %s)", host, days, st.LeafNotAfter.Format("2006-01-02")).data(map[string]any{"daysLeft": days, "notAfter": st.LeafNotAfter}))
	}
	if len(st.UnprotectedKeys) > 0 {
		var fixes []string
		for _, p := range st.UnprotectedKeys {
			if runtime.GOOS == "windows" {
				fixes = append(fixes, fmt.Sprintf(`icacls "%s" /inheritance:r /grant:r "%%USERNAME%%:F"`, p))
			} else {
				fixes = append(fixes, "chmod 600 "+p)
			}
		}
		out = append(out, mk(lvWarn, name, "a remote key is not protected like the LAN CA key (owner only): %s", st.KeyDetail).fix("%s", strings.Join(fixes, " ; ")))
	}
	return out
}
