# web

The web app of the recorder (the former `camui`): the loopback page, the HTTPS listener with its login for the LAN, Live (the WHEP
proxy), Footage, Settings, acknowledgements. Moved here from the nested module `ui/` (module `camui`, `package main`) with `git mv`;
the code, the embedded `static/` and the tests are the ones that were there. Security model and behaviour: `docs/ui.md`.

    func Run(ctx, Options) error            // both listeners until ctx ends (or Options.StopFile appears), 5 s shutdown; the guards run first
    func ParseFlags(args) (Options, error)  // every camui flag and config-file key, token env variables; ParseFlagsTo(args, out, base) adds the usage writer and a base Config
    func RunOneShot(Options, stdin, stdout, stderr) (code int, done bool)  // -version, -print-ca, -set-password, -unlock
    func (Options) Validate() error         // TLS settings, a user for the LAN listener, the loopback guard (*Refusal)
    type Options struct{ Config; Logs cli.LogSource; Controller; Launch *HolocronLaunch; Settings; Admin; StopFile string; ... }
    func LoginUsers(authDir) (int, error)   // `holocron status`: does a login exist
    func LiveSecretFileOf(cfg Config) string // the live secret file the web role's WHEP proxy reads (`holocron doctor`'s login probe)
    func Users(authDir, *slog.Logger) *UserAdmin   // `holocron user`: Add, AddRole, SetPassword, SetRole, Remove, List (no hashes), Unlock (admin.go); ErrUserExists, ErrNoSuchUser, ErrLastAdmin, IsInputError
    type AdminTools interface{ ConfigKeys; SetConfigKey; CameraLogin; SetCameraLogin; PrunePreview; ArchiveStats; LogLevels; SetLogLevel; Autostart; SetAutostart; Health }  // Options.Admin (admin_api.go)
    func CAIfPresent(tlsDir) (CAInfo, bool, error)  // the CA without creating one
    func CAFor(tlsDir) (CAInfo, error); CACertificatePEM(tlsDir); WriteCAInstructions(w, CAInfo); RotateCA(tlsDir)   // `holocron tls`
    type SettingsWriter interface{ PutCameras(ctx, path, []CameraPut); PutConfig(ctx, path, map[string]any) }  // Options.Settings

`holocron web` calls these functions with `Logs` set to the process's logx logger (component `web`, request lines at DEBUG;
with no `Logs`, slog text lines on stdout with the request lines at INFO) and `Launch` set. Nothing in the security chain (Host/Origin guard, content-type rule, token on loopback, session gate and
view-only gate on the TLS listener, the WHEP exception, certificate handling) was changed by the move.

## The Controller seam (`controller.go`)

    type Controller interface{ Name(); Status(ctx); Start(ctx, scope); Stop(ctx, scope); SetRecord(ctx, camera, on); Reload(ctx); TaskStates() }

`APIController` uses `ctlapi.Dial(root)`:
`GET /v1/state` (Status, task chips), `POST /v1/stop`, `POST /v1/cameras/{name}/record`, `POST /v1/reload` (the Admin tab's `POST /api/admin/discover`, `.../discover/fix` and `.../discover/macs` (`discover.go`: the scan of [internal/discover](../discover/README.md), one at a time, on the request's context; the two writes take only the changes of the last scan's report, kept in memory). `POST /api/admin/reload`), with the request's actor and action id
in the headers. The choice is made per request and cached for 5 s (a start or a stop through `POST /api/control` expires it, so a Start right after a Stop is not refused as "already running"): the API controller when `<root>/_state/ctl.addr` answers within
1 s, the API controller in its "stopped" form when it does not (Start runs `<holocron> up --detach` when
`Launch` is set, otherwise answers 409 "start it with holocron up"; Stop, the record toggle and Reload answer 409).
`GET /api/status` reports the choice in `controller`. It also reports the running build in `app` (`version` is `internal/web.version`, the same ldflags value `holocron version` prints); `index.html` is served with that version in `<meta name="holocron-version">` (`stampedIndex`, `withIndex` in `main.go`; no new route), and `app.js` shows it in the footer and announces a newer `app.version` from a poll. In the Go system `PUT /api/cameras` and `PUT /api/config` go to `Options.Settings` (a `SettingsWriter`: the holocron web role
supplies one over the shared edit helpers of `internal/app` and reloads the supervisor; the page's name and stream rules still run
first, the address check is the writer's so `host:port` is accepted, and a blank stream is `stream1`; a writer's `invalid` rows
answer 422 with the fields, an `ErrRefused` 422, any other error 500, nothing written), and answer 501 only when no writer was
supplied; `Config.CamerasPath` / `Config.ConfigPath` point the readers at `cameras.json` and
`holocron.config.json`.

## Roles and the access table (`access.go`)

Users are `admin` or `viewer` (a record without a role is an admin). `routeAccess` gives every registered pattern a class:
public (the sign-in page), viewer (the page, status, Live, Footage, `/api/tls/*`, sign-out) or admin (everything else: controls,
record toggles, acknowledgements, Settings reads and writes, `/admin.js`, `/api/admin/*`). `authService.gate` asks the mux which
pattern the request will run (`mux.Handler`), so path tricks are judged as their target; no session 401, a viewer on an admin
route 403 `forbidden: admins only` plus an audited `access.denied` record, an unclassified pattern 403 for everybody. The role is
re-read from `users.json` on every request. The loopback listener and the token mode have no roles: admin. Tests:
`TestEveryRouteHasAnAccessClass` (source scan both ways, run-time refusal), `TestRoleMatrixOverEveryRoute` (every route of
`roRoutes` against no session, viewer, admin, view-only viewer and admin, loopback, token), `TestRoleGateSeesThroughPathTricks`,
`TestDemotionTakesEffectOnTheNextRequest`.

## Remote access (`remote.go`)

With `Config.RemoteHost` set (only from `web.remoteHost` in holocron.config.json, `json:"-"`), the HTTPS listener's Host
allowlist adds that name, and `authService.gate` treats a request whose TCP peer is public (`PeerIsRemote`: not loopback,
RFC 1918, ULA, link-local, CGNAT, unspecified; unparsable is remote; no forwarding header is read, except from the one
`web.trustedProxy` peer, below) as remote: its Host must be
RemoteHost, its effective role is viewer, the view-only allow-list applies whatever `TLSReadOnly` says, its session is held to
`remoteSession` (12 h idle, 7 days), its sign-in takes the extra `remoteLimiter` bucket (2 a minute, 3 banked, IPv6 by /64),
and `remoteHeaders` adds HSTS (one day), nosniff and API no-store. RemoteHost has its own CA (`tlsca.go`:
`newRemoteCertManager`, files `ca-remote.crt`/`.key`, `leaf-remote.crt`/`.key`; a critical constraint permitting exactly
that DNS name and excluding every IP, `remoteCAProblem` checks it, `ensureRemoteCA` replaces a CA for another name) and
`serverCerts.GetCertificate` serves its leaf iff the SNI equals RemoteHost; the LAN leaf is untouched. `GET /api/tls/ca.crt`
(`?ca=remote` for the remote CA) and `/api/tls/info` answer 404 to remote peers; `/api/auth/me` says `remote`.
`RemoteCertState` feeds doctor. Tests: `tlsremote_test.go`. `RemotePolicy`, `UserRoles` and `ReadSignInFailures` feed `holocron doctor`'s `web.remote`. Tests:
`remote_test.go`. Guide: [docs/ui.md](../../docs/ui.md#reaching-holocron-from-outside-the-home-network).

## Client address and the trusted proxy (`clientaddr.go`)

Every decision or record that used the TCP peer on the HTTPS listener goes through `authService.clientIP` (the effective
client address) and `authService.netClass` (`lan`, `tailnet` or `remote`); `peerAddr` is the raw peer, for the loopback
listener only. With `Config.TrustedProxy` set (only from `web.trustedProxy`, `json:"-"`, checked again by `trustedProxyOf`),
a request whose peer is exactly that address has its client read from the right-most `X-Forwarded-For` entry; a missing,
empty or non-address entry falls back to the peer; every other peer's header is ignored. `tailnetV4` and `tailnetV6`
(`100.64.0.0/10`, `fd7a:115c:a1e0::/48`) are the `tailnet` class from any source; a tailnet client is granted what a LAN client
is. A public client behind the proxy is remote even with `RemoteHost` empty, and the gate then refuses it (its Host cannot
name an empty `RemoteHost`). Users of the effective address: `gate` (class, `denied` records, presence), `audit` and the
sign-in throttles (`handleLogin`), `whoOpened` (live table), `noteBandwidth` (three buckets), the CA `lanOnly` check, and
`ReadSignInFailures` (reads what `auth.log` holds). Tests: `trustedproxy_test.go`. Guide:
[docs/ui.md](../../docs/ui.md#behind-a-reverse-proxy-or-a-tunnel).

## The Admin tab (`admin_api.go`, `static/admin.js`)

`/api/admin/*`, each a `web.admin.*` Action through `handleAction` (GETs too, so reads leave records; `Audit` for changes and for
`users.list`, `tls.ca`, `tls.print`, `secret.status`, `autostart.status`). Users and TLS use `UserAdmin` and the TLS facade of
this package directly (with `Run` sharing one `authService` between both listeners when `TLSListen` is set, so lockouts are
visible and an unlock applies at once); the rest goes to `Options.Admin` (`AdminTools`, supplied by `cmd/holocron`'s
`webAdmin`; nil: 501). `GET /api/admin/health[?group=a,b]` (`web.admin.health`, read-only, not audited: its records are DEBUG) is
`AdminTools.Health(ctx, groups) (report, checkedAt, err)`: `holocron doctor --json`'s document run inside the web role, answered as
`{"ok":true,"health":...,"checkedAt":...}`; an unknown group is a 400 naming `HealthGroups`; the request's own context ends the checks
when the browser goes away (cmd/holocron shares one run between concurrent requests and caches it 5 s). `POST /api/admin/reload`
(`web.admin.reload`, audited) is `Controller.Reload` under the lock of the controls: 409 when the supervisor is not running. The Health section of `admin.js`
fills its nodes with `textContent` only. Key, camera-login, CA and autostart changes take the one-at-a-time lock of Settings and the controls (409 while another runs); role changes and removals are serialised inside `UserAdmin` with their last-admin check. `admin.js` (and so the tab's
markup) is served to admins only; `index.html` holds an empty placeholder.

## Rule R2 (`actions.go`)

Every mutating route is registered with `handleAction(mux, runner, "POST /api/control", ActionControl, handler)`: the handler runs as
a `cli.Action` through `cli.Runner`, which writes `action.begin` (DEBUG) and one `action.result` (INFO ok, WARN for a 4xx, 501 or
503, ERROR for other 5xx or a panic, which also answers 500) with action `web.*`, actor `web:<user>` / `web:loopback` /
`web:anonymous`, target, result, `duration_ms`, `action_id`, `audit=true`. `TestEveryRouteIsClassified` fails for a mutating route
registered without it, and for an action name that is not registered. The older `auth.*` records of the login handlers stay.

## Tests

`go test ./internal/web/...` (about 20 s). New: `controller_test.go` (a fake control endpoint), `actions_test.go` (records, actors,
DEBUG request lines, a panic).
