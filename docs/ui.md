# The web app

Holocron's web app is a browser page served by the `holocron` program itself: Dashboard, Settings, Footage, Live, and for the LAN a Phone tab and an Admin tab. This document describes what the code does (`internal/web`, `cmd/holocron`). Behaviour that was read in code but not run on a machine says so; anything not established is marked `UNVERIFIED`, and `documented-only` marks text taken from a repository note rather than from the code.

## How it works

- **One binary, nothing to deploy.** The page, its scripts and style sheet are embedded in `holocron` (`internal/web/main.go`, `//go:embed static`). The web app runs as the **web role**.
- **It owns no state.** Status is a read of `<root>/_state/status.json`; control actions go to the supervisor's control API; Settings saves use the same edit helpers as `holocron cam` and `holocron config set`; the Footage index comes from the file names in the archive.
- **No camera credential reaches the browser.** `GET /api/status` is passed through a redaction: keys `password`, `username` and `RelayBase` are dropped, and anything shaped like a URL or an IPv4 address in a string becomes `[redacted]` (`internal/web/api.go`, `Redact`, `ScrubText`). Live view sends the browser no relay address, login or path name (see [Live view](#live-view)). The only camera addresses that cross the API are the ones the Settings tab shows for editing.
- **A web page you visit cannot drive it.** Every request passes the guard in `internal/web/guard.go` before any handler: the `Host` header must be an allowed name (against DNS rebinding); on `/api/` a `Sec-Fetch-Site` other than `same-origin` or `none`, or an `Origin` that is not the address the request went to, is refused with 403; a state-changing request with a body must be `application/json` (else 415). The one exception is `POST /api/live/{camera}/whep`, which carries `application/sdp`. A request with neither `Origin` nor `Sec-Fetch-Site` (a script, `curl`) passes these checks.
- **Every change is a logged action.** Mutating routes run as `cli.Action`s named `web.control`, `web.record`, `web.cameras.put`, `web.config.put`, `web.acknowledge`, `web.login`, `web.logout`, `web.setup`, `web.live.create`, `web.live.delete` and `web.admin.*` (`internal/web/actions.go`, `admin_api.go`). Read the log with `holocron logs --component web`.

## Tested clients

What the author has actually run, so you can judge the rest:

- **Tested:** a Windows PC (Firefox 158 appeared in the live-view diagnostic of 22 Oct 2026) and an Android phone: Dashboard, sign-in and live video over the home network, and since 29 Oct 2026 over the internet on 5G through [remote access](#reaching-holocron-from-outside-the-home-network) (the internet test used Firefox for Android).
- **NOT tested: iPhone and iPad** (iOS and iPadOS, in any browser). Nothing in this guide about iOS has been run on a real device: the iPhone certificate steps follow the usual iOS procedure and are unverified, and whether iOS accepts the remote CA (its name constraint) and its 199-day certificate is UNVERIFIED.
- **Not tested by the author:** other browsers and systems (Chrome, Edge, Safari on a Mac, Firefox on Linux; Firefox on a Mac is tested for live video, see the Firefox note below) for this app. The stress tests in [tests/stress/live-view](../tests/stress/live-view/README.md) measured how much CPU and GPU Chrome and Edge need to decode six streams on a PC; that measures the design, it is not a test of the app on those browsers.

## Starting it

| How | What happens |
|---|---|
| `holocron up` | Starts the host, supervisor, relay, live relay and the web app. The host runs the web app as a managed child: `holocron <global flags> web --stop-file <root>/_state/web.stop` (`internal/app/web.go`). If the child exits, the host restarts it and raises an alert ("the web app stopped unexpectedly and is being restarted"). `--detach` waits for an honest start and then prints `web app: http://<web.listen>/ is answering` (`cmd/holocron/nvr.go`). |
| `holocron up --only host` | Everything except the web app. |
| `web.enabled` false in `holocron.config.json` | `up` starts no web app (`internal/config/KEYS.md`). |
| `holocron web` | Runs the web app alone, in the foreground (diagnostics). Defaults come from `holocron.config.json` (`web.listen`, `web.tlsListen`, `web.tlsDir`, `web.authDir`); flags override them. A port already in use fails with `bind <address>`. |
| `holocron open [camera]` | Opens `http://127.0.0.1:8787/#live` (or `#live/<camera>`) in the default browser (`rundll32` on Windows, `open` on macOS, `xdg-open` elsewhere). The address is `web.listen`, with an empty or wildcard host replaced by `127.0.0.1`. `--print` only prints it. It refuses when `web.enabled` is false or nothing answers on `web.listen`. It never uses the HTTPS address. |

Flags of `holocron web` (`internal/web/main.go`): `-listen`, `-tls-listen`, `-tls-dir`, `-auth-dir`, `-tls-readonly true|false`, `-config FILE` (a JSON file), and the one-shot jobs `-print-ca`, `-set-password USER`, `-unlock USER`, `-version`. The one-shot jobs have commands of their own (`holocron tls ca`, `holocron user add`, `holocron user passwd`, `holocron user unlock`); prefer those.

Keys that only the `-config FILE` of `holocron web` or the environment can set (they are not `holocron.config.json` keys, whose unknown `web.*` entries are ignored with a warning, `internal/config/web.go`):

| Setting | Config file key | Environment | Flag |
|---|---|---|---|
| Sign-in token for a non-loopback `web.listen` | `token` | `CAMUI_TOKEN` | none |
| View-only HTTPS listener (default true) | `tlsReadOnly` | `CAMUI_TLS_READONLY` | `-tls-readonly` |
| Extra names on the server certificate (at most 4) | `tlsHosts` | none | none |
| Extra allowed `Host` names | `allowedHosts` | none | none |
| Seconds a hidden Live page keeps its streams | `liveHiddenGraceSeconds` | `CAMUI_LIVE_HIDDEN_GRACE` | none |

`holocron up` starts the web child without `-config`, so under `up` only the environment variables apply. The child inherits the environment of the host process (`internal/osx/scope_unix.go`, `scope_windows.go`); whether the autostart entry created by `holocron install` carries your variable is `UNVERIFIED`.

## Addresses and ports

| Listener | Setting | Default | Scheme | Sign-in |
|---|---|---|---|---|
| Loopback | `web.listen` | `127.0.0.1:8787` | HTTP | none: whoever reaches it is the owner and an admin |
| LAN (phones, a second PC) | `web.tlsListen` | off (empty) | HTTPS | required |

Both are changed in `holocron.config.json` and applied with `holocron restart --detach`.

**Loopback guard.** The web app refuses to start on a `web.listen` that is not exclusively loopback unless a token of at least 16 characters is configured (`internal/web/config.go`, `Validate`). With a token every request needs it: as the `camui_token` cookie, an `Authorization: Bearer` header, or once as `?token=`, which is moved into a cookie (`internal/web/token.go`). For other devices prefer the HTTPS listener below, which has a real sign-in; the token mode has no users or roles.

**HTTPS listener.** A second listener, off by default; the loopback one is not affected. It needs a private IPv4 address of this PC and at least one user. See [HTTPS on the LAN: a phone or a second PC](#https-on-the-lan-a-phone-or-a-second-pc).

`holocron status` shows the web role (pid, listen address, whether the HTTPS listener is on, whether a login exists). `holocron doctor --group web` checks the process, `GET /api/status` on the loopback address, the TLS handshake and certificate expiry, the local CA, that a user exists, and ERROR records of the last hour.

## First run: the setup page and signing in

- **Loopback needs no sign-in.** Open `http://127.0.0.1:8787/` and everything works as an admin.
- **First user.** While no user exists, `http://127.0.0.1:8787/setup` (loopback only) shows "Create the first user": a user name, the password twice, **Create user**. The user is an admin. Once any user exists, `/setup` and `POST /api/auth/setup` answer 404, and the page says "A user already exists." On the HTTPS listener these routes never exist (`internal/web/auth_service.go`).
- **Or from the command line**: `holocron user add anna` reads the password from standard input (typed without echo when stdin is a terminal). A user name is 1 to 64 characters from `A-Z a-z 0-9 . _ -` (case-insensitive); the password is 12 to 128 characters and must not equal the name; there are no other rules.
- **The LAN listener will not start with no user.** With `web.tlsListen` set and no user the web app refuses to start (`ValidateTLSUsers`). Create the user first, then set `web.tlsListen`.
- **Sign-in page** (HTTPS listener): **Username**, **Password**, **Sign in**. Without a session, a browser page request is redirected (303) to `/login?next=<path>` (the target is kept only if it is a same-origin path); an API call gets 401 `{"error":"authentication required"}`. After sign-in the header shows the user name and **Sign out**. White space around the user name (a phone keyboard often appends a space after a suggested word) is ignored by the sign-in, setup and Admin forms, in the lookup, the per-name lockout and `auth.log` alike (`formUsername`, `auth_store.go`); the password is taken exactly as typed.
- **Sessions.** Cookie `camui_session` (`Secure; HttpOnly; SameSite=Strict; Path=/`), 30 days. A session ends after 7 days without use or 30 days after sign-in, at **Sign out**, and when that user's password is changed or the user is removed. The server keeps only the SHA-256 of the token, in `sessions.json` (`internal/web/auth_sessions.go`, `auth_service.go`). Passwords are stored as PBKDF2-HMAC-SHA256 with 600,000 iterations and a random salt (`auth_password.go`).
- **Slow clients.** The HTTPS listener gives a request 10 s for its headers and 30 s in all, body included, and closes an idle connection after 120 s. Responses have no time limit, so live view and long downloads are not cut (`tlsserver.go`).
- **Last sign-in.** Each successful sign-in is noted per account in `signins.json`, apart from `users.json`. An account that signed in only before Holocron recorded it shows `never`.
- **Files.** `users.json`, `sessions.json`, `signins.json` and `auth.log` live in `web.authDir`; empty means `%LOCALAPPDATA%\IPCCTV\camui\auth` on Windows, otherwise the user cache folder `IPCCTV/camui/auth` (`internal/web/config.go`, `defaultAuthDir`). Never put them in the repository.

### Lockout and `user unlock`

Two independent protections on the sign-in (`internal/web/auth_throttle.go`, `auth_service.go`):

- **Per client address** (the TCP peer; forwarding headers are never trusted, except from the one address named by [`web.trustedProxy`](#behind-a-reverse-proxy-or-a-tunnel), where the client it names is the address): 10 attempts a minute with a burst of 5, then 429 with `Retry-After`.
- **Per user name and network class** (home network, tailnet, internet), existing or not, so failures from the internet never lock the same name's sign-in at home: the first 4 consecutive failures cost nothing; the 5th locks the name for 30 s, and each further failure doubles it up to 15 minutes. While locked, even the correct password is refused (429 with `Retry-After`). A success resets the count; the count is forgotten after 24 hours of quiet. The counters are in the web app's memory, so restarting it clears them. A device already signed in is not affected.
- An unknown name and a wrong password answer identically: `Invalid username or password`.
- `auth.log` in the auth folder records time, client address (the peer, or behind a trusted proxy the client it named), attempted name and result (`ok`, `fail`, `throttled`, `locked`), plus sign-outs and unlock requests, and one `event=session result=new-address` line the first time a session is used from an address other than the one it was signed in from (once per address, at most 8 per session per run; the session stays valid, and the console log carries it as a WARN); never a password, hash or token. It is cut at 1 MiB to `auth.log.1`.

To lift a lockout at once: `holocron user unlock anna`. It drops a marker file in `<authDir>/unlock/`; the running web app forgets the failures of that name at the next sign-in attempt for it (`auth_cli.go`, `auth_service.go`). The Admin tab shows a "Locked out" column and an unlock action for the same purpose; the column is only meaningful while the LAN listener runs (`lockoutsKnown` in `GET /api/admin/users`).

## Roles: admins and viewers

Every user is an **admin** or a **viewer**: `holocron user add <name> --role viewer`, `holocron user role <name> admin|viewer`, or the Admin tab. A record with no role counts as admin (`effectiveRole`, `auth_store.go`).

One table decides who may call what: `routeAccess` in `internal/web/access.go` gives every registered route a class (public, viewer or admin). The LAN session gate asks the mux which route a request will really run, so path tricks are judged as their target; an unclassified route is refused for everybody (403).

| Class | Who | Routes |
|---|---|---|
| public | nobody signed in | `GET /login`, `/login.js`, `/style.css`, `POST /api/auth/login`, `GET /api/auth/me` |
| viewer | any signed-in user | the page and its assets (`GET /`), `GET /api/status`, `/api/footage`, `/api/clip`, `/api/live`, `POST /api/live/{camera}/whep`, `DELETE /api/live/session/{id}`, `GET /api/tls/ca.crt`, `/api/tls/info`, `POST /api/auth/logout` |
| admin | admins only | everything else: `POST /api/control`, `/api/cameras/{name}/record`, `/api/acknowledge`, `GET` and `PUT /api/cameras`, `/api/config`, `GET /admin.js`, every `/api/admin/*` route, and (loopback only) `GET /setup`, `/setup.js`, `POST /api/auth/setup` |

- **A viewer watches**: Dashboard, Footage, Live and the Phone tab. A viewer's refused call gets 403 `forbidden: admins only` and a WARN audit record (`access.denied`, action `web.access`). The page hides Settings and Admin for a viewer and shows a note; the server decides regardless.
- **Order of checks on the LAN listener**: no session 401, then role 403, then view-only 403, then the Host/Origin guard (`tlsserver.go`).
- **There is always an admin.** The last admin cannot be demoted (`user role`, Admin tab). `user remove` refuses the last admin while other users remain; from the command line the very last user may go (with `--force` while `web.tlsListen` is set); from the Admin tab the last admin is never removable (`admin.go`).
- **Changing a role or password ends that user's sessions** (an admin changing their own in the Admin tab stays signed in).
- **The loopback listener has no roles**: `GET /api/auth/me` there answers `loginRequired: false, role: admin`.

**View-only HTTPS (default).** `tlsReadOnly` defaults to true: even an admin on the HTTPS listener can only watch. It is an allow-list (`readOnlyAllowed`, `tlsserver.go`): a few GETs (status, live, cameras, config, footage, clip, `/api/tls/*`, `/api/auth/me`, and `/api/admin/sessions`, which only an admin gets and which only reads: [Who is online](#who-is-online-and-who-is-watching)), the Live WHEP calls, and sign-in and sign-out. Everything else, including every other `/api/admin/*` route, is refused with 403 `read-only: this address can only watch`. The page then shows "This address is view-only", makes Settings inert and hides the Admin tab. `-tls-readonly false` (or `CAMUI_TLS_READONLY=false`) gives a signed-in LAN admin full control; a viewer is still refused every change. There is no `holocron.config.json` key for it.

## The tabs

The header shows the tabs, a status chip with "updated N s ago" (the page polls `GET /api/status` every 5 s), and on the HTTPS listener the user name and **Sign out**. The address fragment selects a tab: `#dash`, `#set`, `#foot`, `#live` (`#live/<camera>` for one camera), `#phone`, `#admin`; an unknown fragment shows the Dashboard. Viewers do not get Settings or Admin; Phone exists only on the HTTPS listener; Admin is hidden on a view-only listener (`detectAccess` in `app.js`).

**Version.** Under every tab the page footer ends with `Holocron <version>` (for example `Holocron v1.1.2`; `dev` for a development build): the version the page was served with, which the server writes into `index.html` as `<meta name="holocron-version">` when it serves it (`stampedIndex` in `main.go`; `GET /api/status` also reports the running build as `app`: `version`, `os`, `arch`, `go`). Only the page itself carries it, which on the HTTPS listener needs a session: the sign-in page, the first-user setup page and the "Holocron has stopped" panel show no version, so an anonymous visitor on the LAN learns nothing about the build. When a poll reports another `app.version` than the page was served with (Holocron was upgraded while the page stayed open), a notice appears at the top: "Holocron was updated to <new>. Reload this page (Ctrl+F5) to use it." with a **Reload** button. It is a polite status region filled once per new version (it does not repeat on every poll, and is cleared if the old version answers again); it has no close button. After a stop the "Holocron has stopped" panel reloads the page by itself, so the reloaded page already belongs to the new version. A page loaded from a build before this feature cannot show the notice.

### Dashboard

The Dashboard shows state, not commands. From the top:

- **Status summary** (`#summary`, a polite live region: `role="status"`, rewritten only when its words change, so a screen reader hears each change once). One verdict, an icon plus a word ("All good", "Needs attention", "Not recording", "No status", "No connection"; colour is never the only cue), and one sentence, built only from `GET /api/status`: `supervisor.running` and `reason`, each camera's `Record` and `Alive`, `Disk.FreeGB` against the reserve, and `Disk.ProjectedDaysRemaining`. Examples: "Recording 6 of 6 cameras. Nothing needs attention.", "2 of 6 cameras are not recording." (each camera's name is a link that scrolls to its row and focuses its Record switch), "Holocron is not recording." (supervisor stopped, or the status file claims running but its process is gone), the disk at its reserve or under 4 days of headroom (with a link to Admin > Health for admins), "This page cannot reach the web app." (no answer, and no stop was asked for). Switched-off cameras are mentioned, not counted as a problem.
- **Persistent notices** for the last unexpected stop and the last window close, kept after the recorder is back until an admin presses **Dismiss** (`POST /api/acknowledge`). The dismissal is keyed to the event's timestamp and stored beside `status.json` in `camui-acknowledged.json`, so a later stop shows again.
- **"Holocron is not running"** notice, only while `supervisor.running` is false. That is the case where this page is served by `holocron web` on its own: under `holocron up` the page stops with the rest, so it never offers a Start there. The notice gives `holocron up --detach`; an admin also gets one **Start Holocron** button (`POST /api/control` `{"scope":"all","action":"start"}`: runs `holocron up --detach` with the web role's own global flags; 409 "the supervisor is already running" when the control endpoint answers; measured 2026-10-28 on a Linux sandbox: 0.52 to 0.54 s). While it runs the button reads "Starting... Ns" and a progress line says what is running and how long it usually takes.
- **Tiles**: Footage headroom (projected days), Free space, Archive (GB and segments).
- **Cameras table** (compact rows below 760 px): camera (with segment count and GB, or "No footage since ...", or the camera note below), status chip (Recording; Unstable after 3 or more restarts in the last hour, the level where `holocron doctor` warns; Camera offline; Not recording; Stopped), input (Relay or Direct), time since the last closed segment, restarts in the last hour, and a **Record** switch (`role="switch"`, On or Off in words).
- **Recent events** and **Services** (two rows: `holocron supervisor` and `holocron web`, plus the supervisor's own verdict).
- **The full health check is in the Admin tab** (first section, see [The Admin tab](#the-admin-tab)); from a terminal it is `holocron doctor`.

**Camera note.** A camera's last error (`LastError` and `LastErrorAt` in `status.json`, the supervisor's own text) is shown under its name in words, with the time in the viewer's local time and whether it is handled. The supervisor's texts are mapped: `ffmpeg exited with code 0 after Ns` is "the camera stream ended after <duration>" (ffmpeg ended normally because its input stream ended), another exit code is "the recorder stopped unexpectedly (exit code N) after <duration>", the watchdog's stall kill is "the recording stalled (no new footage for <duration>)", `failed to start: ...` is "the recorder could not start"; any other text is shown as it is ("the recorder reported: ..."). The second sentence says the state: "Restarted automatically; recording resumed." in a muted note with an info icon while the camera is recording, "Not recording now." in the error colour with an error icon while it is not. Example: "At 12:03 the camera stream ended after 4 h 40 min. Restarted automatically; recording resumed." The original text is in the note's tooltip and under a **Details** disclosure, which stays open across polls. A note more than 24 h old on a recording camera is shown under Details only, the usual line stays; without a `LastErrorAt` the note has no time. "No footage since ..." still wins over the note. The note is not a live region, and it does not change the status summary: a restart the supervisor recovered from leaves the verdict at "All good".

**Record switch** (admins): `POST /api/cameras/{name}/record` with `{"enabled": true|false}`, through the supervisor; 409 naming `holocron cam enable|disable` when the supervisor is not running. Switching off asks nothing; a toast at the bottom of the window says "Recording switched off for <camera>" and offers **Undo** for 8 s (the countdown pauses while the pointer or the focus is on it), which switches it back on through the same endpoint; the switch itself is always the way back. Switching on needs nothing. Results are announced through a polite live region; one action at a time (409 "another action is still running").

Reloading the configuration and stopping Holocron are in **Admin > System**, not on the Dashboard (see [The Admin tab](#the-admin-tab)).

### Design principles

The Dashboard and Admin > System follow these, each from a primary source (fetched 2026-10-28):

- **Status first, at a glance**: the top answers "is Holocron recording, and does anything need me?" without scrolling or clicking ([NN/g, 10 usability heuristics: visibility of system status](https://www.nngroup.com/articles/ten-usability-heuristics/); [NN/g, dashboards: at-a-glance information](https://www.nngroup.com/articles/dashboards-preattentive/)).
- **Show state, not commands; no control that cannot work**: Start appears only where it can run, Stop only where it belongs ([NN/g, visibility of system status](https://www.nngroup.com/articles/visibility-system-status/); restart lives in settings in [Home Assistant](https://www.home-assistant.io/common-tasks/general/restarting/) and [Frigate](https://docs.frigate.video/configuration/config/)).
- **Routine actions without confirmation, with undo**: the Record switch and Reload ([NN/g, confirmation dialogs](https://www.nngroup.com/articles/confirmation-dialog/); [Apple HIG, alerts](https://developer.apple.com/design/human-interface-guidelines/alerts); [Material components, snackbar with an undo action](https://github.com/material-components/material-components-android/blob/master/docs/components/Snackbar.md)).
- **A typed confirmation only for the disruptive action, away from routine use**: Stop in a Danger zone, a dialog that says what stops and how to start again, STOP typed ([NN/g, confirmation dialogs](https://www.nngroup.com/articles/confirmation-dialog/); [Primer, confirmation dialog](https://primer.style/product/components/confirmation-dialog/guidelines)).
- **Dialog focus**: initial focus on Cancel, Tab stays inside, Escape cancels, focus returns to the opener ([WAI-ARIA APG, modal dialog](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/); [Primer, confirmation dialog accessibility](https://primer.style/product/components/confirmation-dialog/accessibility)).
- **Explain what happened**: "Holocron has stopped" instead of "Server unreachable" ([NN/g, visibility of system status](https://www.nngroup.com/articles/visibility-system-status/)).
- **Accessible status**: live regions for the summary and results ([WCAG 2.2, 4.1.3 Status Messages](https://www.w3.org/WAI/WCAG22/Understanding/status-messages.html)); colour never alone ([WCAG 2.2, 1.4.1 Use of Color](https://www.w3.org/WAI/WCAG22/Understanding/use-of-color.html)); the Undo countdown pauses ([WCAG 2.2, 2.2.1 Timing Adjustable](https://www.w3.org/WAI/WCAG22/Understanding/timing-adjustable.html)); 44 px targets on a phone ([WCAG 2.2, 2.5.8 Target Size](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum.html)); text contrast at least 4.5:1.

### Settings

Admins only. Reads `GET /api/cameras` and `GET /api/config`; saves with `PUT /api/cameras` and `PUT /api/config`. Both go through the same helpers as `holocron cam` and `holocron config set`: validated first, written atomically, order and fields the page does not show are kept (a camera's `MAC` among them), and a problem answers 422 with the fields at fault and writes nothing. Afterwards the running supervisor is asked to reload through the control API and the page says whether it did; a request that changes nothing writes nothing (`cmd/holocron/settings.go`).

- **Cameras** (`cameras.json`, schema in [`internal/config/KEYS.md`](../internal/config/KEYS.md#camerasjson)): rows of **Name**, **Address** (host or `host:port`), **Stream** (blank means `stream1`), **Record** and **Login**, with **Add camera**, **Save cameras**, **Discard**. The page also requires: a name of at most 48 characters, none of `< > : " / \ | ? *`, no control characters, no trailing dot, not a reserved Windows device name (`CON`, `NUL`, `COM1` ...), no two names that would share an archive folder; a stream of letters, digits, `.`, `_`, `-` (1 to 64). No credentials are in this file.
- **A camera's own login** ([how it works](configuration.md#a-cameras-own-login)): the **Login** column says "Own login set" or "Uses the shared login"; **Change** opens a **Camera user name** and a **Camera password** field (a new camera has them open). The fields are write-only: a stored value is never sent to the page, a blank field keeps it, a camera without one needs both or neither, and **Use the shared login** deletes the stored one. They travel in the `PUT /api/cameras` body (`loginUser`, `loginPassword`, `loginClear`; `GET` answers `login` as `own`, `shared` or `half`) and go to the secrets store only. Renaming a row moves its login, removing it deletes it, and a save that deletes or overwrites a stored login asks first. While Holocron runs, a changed login of an existing camera says "Restart needed". CLI: `holocron cam set <name> --login` and `--shared-login`.
- **Find cameras on the network** (a panel under the camera list; [what the scan does](configuration.md#find-cameras-on-the-network)): **Discover** runs the scan of `holocron cam discover` with its automatic networks and bounds, and lists each camera of the file (known, moved, ambiguous, missing, not checked) and each other device that answered (new, or not a camera), with its address and hardware address. The scan finds devices by the RTSP port; it cannot learn a camera's stream name or login. **Add** on a new device puts an unsaved row in the camera list (name `Camera <last number of the address>`, its address and hardware address, stream `stream1`, login fields open): check the stream, type the login, turn **Record** on, then **Save cameras**. Changing that row's address drops the hardware address. **Fix address** on a moved camera does what `--apply` does for that camera, and **Save hardware addresses** what `--save-macs` does; both wait while the camera list has unsaved edits, and refuse a camera edited since the scan. One scan runs at a time; leaving the page stops it. To scan another network use `holocron cam discover --subnet`. The routes are `POST /api/admin/discover`, `.../discover/fix` (`{"camera":"<name>"}`) and `.../discover/macs`: admins only, and refused on a view-only address, where the panel is hidden.
- **Recording** (`holocron.config.json`): the four keys `SegmentSeconds` (60 to 3600, whole seconds; the page offers 5, 15, 30, 60 minutes), `ReserveGB` (1 to 100000), `PruneHysteresisGB` (0 to 10000), `MaxRetentionDays` (1 to 365; blank removes the age limit). These ranges are narrower than `holocron config set` accepts. **Archive location** is shown, never edited.
- **Everything else** in `holocron.config.json` is reachable from the Admin tab's "Settings keys" (the `holocron config set` allow-list) or with `holocron config set`. Keys: [`internal/config/KEYS.md`](../internal/config/KEYS.md), prose in [configuration.md](configuration.md).

The message after a save is one of: "Nothing changed; nothing was written.", "Saved. The recorder is not running; the change applies at its next start.", "Saved. The running recorder has reloaded.", or "Saved. The running recorder did not take a reload (...); it picks the change up on its own within Ns." For a camera change "reloaded" means the supervisor has re-read `cameras.json`: it starts, stops or restarts the changed cameras' recorders, and when a camera was added, renamed (to another relay path), re-addressed or given another stream it also restarts the relay and, if its paths changed, live view, so the change needs no `holocron restart`. A relay restart interrupts every camera's recording for a few seconds ([how it works](how-it-works.md#transport-the-relay)).

### Footage

Pick a camera, then a date, then a segment.

- **Camera list**: every camera folder in the archive, in `cameras.json` order, with its segment count; a folder whose camera left `cameras.json` is listed last and marked "no longer in the camera list". Folders beginning with `_` are the recorder's own and are not listed.
- **Dates** are newest first ("Today", "Yesterday"). **Segments** are newest first: start time, length, size, and a "recording now" chip on the newest one when it was written in the last 90 s. A banner lists gaps of 5 s or more in the day (up to 4, then "N more gaps"). **Refresh** re-reads; the tab also re-reads on every visit.
- **The index is parsed from file names**, `<Camera>_YYYYMMDD_HHMMSS+ZZZZ.mkv` (or `.mp4`), in the camera folder and its day folders; a file in a day folder counts only under the date in its name. A segment's length is its last-write time minus its start; nothing opens a segment to list it (`internal/web/footage.go`). Layout: see [how-it-works.md](how-it-works.md).
- **Playing a clip**: `GET /api/clip?camera=<name>&segment=<file name>`. ffmpeg remuxes the segment on request to fragmented MP4 with the video copied and the camera audio re-encoded to AAC 64k (`-c:v copy -c:a aac -b:a 64k`), streamed as it is produced, so nothing is converted in advance or stored twice. The response has no length and `Accept-Ranges: none`. The segment being recorded plays up to what is written. The ffmpeg used is `FfmpegPath` of `holocron.config.json`, else `ffmpeg` on the PATH. A remux is cut off after 10 minutes. At most 3 remuxes run at once, and 2 per signed-in account; a request over either cap is answered 429 with `Retry-After: 5`, and the player can retry. Failures: 404 for an unknown camera or segment, 429 over the cap, 502 when ffmpeg cannot start or produces nothing.
- **Safety**: the camera and segment names from the browser are matched against what the archive listing contains and never joined onto a path; the result must resolve inside the archive root and be a regular file (`resolveSegment`).

### Phone

Only on the HTTPS listener, for every signed-in user (a viewer has no Settings, so this is where the CA lives for them; an admin also finds the same panel under Settings). It shows the SHA-256 fingerprint of the local CA, a download link (`api/tls/ca.crt`) and install steps. See [HTTPS on the LAN](#https-on-the-lan-a-phone-or-a-second-pc).

### Admin

Admins only, and not on a view-only listener. See [The Admin tab](#the-admin-tab).

## Live view

The **Live** tab shows the cameras as a grid of tiles. It needs `LiveViewEnabled` set to `true` in `holocron.config.json` (default false) and the live relay running, which starts with the recorder (`holocron up`). Otherwise the tab says why: "Live view is off" (it says to run `holocron live enable`, which sets `LiveViewEnabled` in `holocron.config.json`), "Live view is not running", or "No cameras". `holocron open` jumps straight to it.

**What it shows** (`internal/web/static/live.js`):

- Each tile plays the camera's sub stream (`LiveSubStream`, default `stream2`) when `GET /api/live` offers it (`sub` true), else its main stream. A camera whose recording stream (`Stream` in `cameras.json`) already is `LiveSubStream` has no sub path: its main path is that same stream from the recording relay, and a second pull would spend the camera's second RTSP session for nothing (`relay.LivePaths`). The page re-reads the offer at every poll of the list, so a camera whose stream was changed in Settings switches over once the supervisor has restarted the relay and live view for the change (within `ReconcileSeconds`). The tile shows the name, a state chip (Connecting, Reconnecting, Live, Offline, Error, Paused) and an **Unmute** button. Sound is off until you unmute that tile.
- A subtle chip beside the camera count shows the page's current receive rate (`1.8 Mb/s`) while video plays; see [How much video the viewers receive](#how-much-video-the-viewers-receive).
- The grid fills the window. **Fit** (default) never crops; **Fill** divides the whole area into cells and crops the picture to them. The choice is kept per browser in `localStorage` under `camui.live.fit`. **Fullscreen** puts the grid alone on the screen.
- A click on a tile opens a modal for that camera: the tile's own picture at once, then the **main** stream (chip "HD loading...", then "HD"; "HD unavailable" with **Retry HD** if it cannot be had), **Unmute/Mute**, **Fullscreen**, **Copy diagnostics**, **Close**. At most one main session exists at a time. When the tile already plays the camera's only stream (no sub offered, or no main) there is no HD to fetch: the modal shows the tile's picture with its state chip, no HD chip and no **Retry HD** (no control that cannot work, see [Design principles](#design-principles)), opens no session of its own, and **Copy diagnostics** copies the tile's line.
- Deep links: `#live`, `#live/<camera name>` (percent-encoded).
- **Hidden means keep, then free.** Minimising the window or choosing another tab does not close the streams at once; they stay connected for `hiddenGraceSeconds` (default 300; 0 frees at once; -1 never; capped at 86400; see the settings table above for where to set it), then everything is closed and reopens when the page is shown again. This is read from `live.js` (`away()`, `enterAway`, `checkGrace`, `freeNow`), and it is the same for a hidden browser tab or minimised window (`visibilitychange`) and for another camui tab (the Live tab not selected): the grace clock starts, nothing closes before it runs out, and the session is closed with a `DELETE` when it does. Closing the tab or leaving the page (`pagehide`) closes every session at once. While away, the page keeps naming its open sessions to the web app every 30 s (`GET /api/live?open=`, also when another camui tab is showing), so a wall screen kept for hours with `hiddenGraceSeconds` -1 still shows as watching in [Who is online](#who-is-online-and-who-is-watching); once the grace has freed the streams there is nothing to name, and the user shows as online, not watching.
- **Recovery without a reload**: a lost picture reconnects after 1, 2, 4, 8, 15, then 30 s; a connected picture whose frames stand still for 8 s is rebuilt; the page makes at most 20 automatic reconnects a minute; the camera list is re-read every 10 s (5 s while something is wrong, 30 s while hidden). Constants: `live.js` lines 81 to 100.

**How it works.** The browser talks only to the web app. `POST /api/live/{camera}/whep?stream=sub|main` carries the browser's WebRTC offer (`Content-Type: application/sdp`, at most 64 KiB). The web app looks the camera's path up in `status.json`, forwards the offer to the live relay at `LiveWhepAddress` (a loopback `host:port`, default `127.0.0.1:8889`) with a Basic login (user `camlive`, the secret read at each use from the live secret file, 64 hex characters, `LiveSecretPath` or `live_view_secret.txt` in the auth folder) and returns the answer with `201` and `Location: /api/live/session/<id>`, an id the web app minted. The picture then flows from the relay to the browser directly over UDP (`LiveUdpAddress`, default `127.0.0.1:8189`). No browser header is forwarded, no proxy from the environment is used, redirects are not followed.

| Route | Who | Behaviour |
|---|---|---|
| `GET /api/live[?open=id,id]` | viewer | `enabled`, `alive`, `hiddenGraceSeconds`, and per camera `name`, `sub`, `main`, `camAlive`, `restarts`, `lastError`. Names only; `cameras` is empty when live view is off. |
| `POST /api/live/{camera}/whep?stream=sub\|main` | viewer | 201 with the answer SDP. Errors are JSON with generic text: 400 bad `stream` or empty offer, 404 unknown camera or stream not offered, 413 offer too large, 415 not `application/sdp`, 429 too many sessions, 502 "live view is misconfigured" (the relay refused the login, the secret file is missing or not 64 hex characters, or `LiveWhepAddress` is not loopback), 503 "live view is off" or "unavailable", 504 the relay did not answer in 15 s. |
| `DELETE /api/live/session/{id}` | viewer | Closes that session. An id the web app did not mint, older than an hour, or opened by another login is 404; an admin may close any. One login holds at most 8 sessions (the 24 in total and 6 per camera caps still apply). |

At most 24 live sessions at a time and 6 per camera; more is 429.

## Live view on the LAN: media, firewall and stuck tiles

**A tile that is not playing says why**, in plain words: the signalling answer, the ICE and connection state, how many candidates the browser and the server offered and of what class (loopback, private, public, ...), and "No media after 15 s". Only counts and classes are shown, never an address. **Copy diagnostics** puts one `live-diag/3` line on the clipboard to paste into a bug report. From a terminal, `holocron doctor --group live` checks the live side.

**Media on a LAN address.** The page and signalling stay on the web app's addresses, but the video travels over UDP between the relay and the browser. For a browser on another device, `LiveUdpAddress` (default `127.0.0.1:8189`) must be `0.0.0.0:<port>` or this PC's private IPv4 and port, and `LiveAdvertiseHosts` must list the private IPv4 address(es) the browser should use (at most 4; rules in [`internal/config/KEYS.md`](../internal/config/KEYS.md); restart needed). Each is refused without the other, so set both in one command: `holocron config set LiveUdpAddress 0.0.0.0:8189 LiveAdvertiseHosts '["192.168.1.50"]'`. Prose: [configuration.md](configuration.md).

**Firefox** (verified on a Mac on 3 Nov 2026 with the LAN settings below; loopback-only part documented-only, the code agrees in one place): the tile hint in `live.js` says that when the server offers only loopback addresses "some browsers (Firefox) refuse" and tells you to set `LiveAdvertiseHosts`. The repository notes record that Firefox did not connect to a loopback-only media address and played once the settings above were set (`tasks/holocron/todo.md`, items P5 and P13; `tests/stress/live-view/README.md`). On 3 Nov 2026 the Operator set `LiveUdpAddress` to `0.0.0.0:8189` and `LiveAdvertiseHosts` to the Mac's LAN address in one `config set`, restarted, and live video played in Firefox on that Mac, opened at `127.0.0.1`.

**Firewall** (Holocron applies none; documented-only, `UNVERIFIED` on any machine in this review). Windows filters by program. For other devices to reach the media port, allow the program that serves live view (`LiveExePath`, the relay's MediaMTX program when empty) inbound on UDP for your `LiveUdpAddress` port, Private network only. From an elevated PowerShell, adjusting the program path and port:

```powershell
New-NetFirewallRule -DisplayName 'Holocron live view media (UDP 8189)' -Direction Inbound -Action Allow -Protocol UDP -LocalPort 8189 -Program 'C:\mediamtx\mediamtx.exe' -Profile Private -RemoteAddress LocalSubnet
Remove-NetFirewallRule -DisplayName 'Holocron live view media (UDP 8189)'   # to take it away again
```

The rule only helps on a network Windows calls Private (`Get-NetConnectionProfile`). Without a rule, Windows asks the first time a program listens beyond loopback.

## HTTPS on the LAN: a phone or a second PC

An optional second listener serves the whole web app over HTTPS, **behind a sign-in**. It is off by default. There is no plain-HTTP listener on the LAN address.

**Set it up:**

1. Create a user: `holocron user add anna` (password on standard input), or the setup page. Viewers: `holocron user add bob --role viewer`.
2. In `holocron.config.json` set `"web": { "tlsListen": "192.168.1.50:8443" }`. The host must be a private IPv4 address of this PC (`10.x`, `172.16-31.x`, `192.168.x`); `0.0.0.0`, names, IPv6, loopback and public addresses are refused when the web app starts. Reserve the address on the router so it stays put.
3. `holocron restart --detach`, then `holocron tls ca` to get the CA and its fingerprint.
4. Allow the TCP port in the firewall (below), and install the CA on each device.

- `web.tlsDir` holds the CA and the server certificate with their keys (`ca.crt`, `ca.key`, `leaf.crt`, `leaf.key`); empty means `%LOCALAPPDATA%\IPCCTV\tls` on Windows, otherwise the user cache folder. Keep it private and out of the repository.
- TLS 1.2 or newer, HTTP/2 and HTTP/1.1.
- The `Host` the browser uses must be one of the certificate's names: the `web.tlsListen` address, `127.0.0.1` and `localhost` (plus `tlsHosts`, config-file only); another name gets 403 "host not allowed". Open the page by the IP address you configured.
- The view-only default and the roles are described above.

### Signing in on the LAN: users, sessions and brute-force protection

See [First run](#first-run-the-setup-page-and-signing-in) for the sign-in page, sessions and files, [Lockout and `user unlock`](#lockout-and-user-unlock) for the limits, and [Roles: admins and viewers](#roles-admins-and-viewers) for what each user may do.

Commands (all take `--auth-dir`, default `web.authDir`):

| Command | Does |
|---|---|
| `holocron user add <name> [--role admin\|viewer]` | Adds a user (default admin); refuses an existing name. |
| `holocron user passwd <name>` | New password from standard input; ends that user's sessions. |
| `holocron user role <name> admin\|viewer` | Changes the role; ends that user's sessions; the last admin cannot be demoted. |
| `holocron user remove <name> [--force]` | Removes the user and its sessions. |
| `holocron user list [--json]` | Names, role, creation time and last sign-in on the HTTPS listener (`never` when none is recorded; `lastSignIn` is left out of the JSON); never hashes. The Admin users table shows the same. |
| `holocron user unlock <name>` | Lifts a sign-in lockout in a running web app. |
| `holocron user sessions [--json] [--end <loginId>]` | Who is signed in and who is watching which camera, asked of the running web app ([Who is online](#who-is-online-and-who-is-watching)). `--end` ends one login session. |

### Who is online and who is watching

An admin can see who is signed in and who is watching which camera, right now. It costs the Raspberry Pi nothing noticeable: no disk write, no timer, no goroutine and no extra poll. Every number is read from memory (`admin_sessions.go`, `presence.go`, `live.go`; the cost is reasoned from the code, not measured: [Cost](#cost-of-the-online-list)).

**Where it comes from.**

- The **live-view table** (`liveHub`, in memory, at most 24 entries) now remembers for each session the user, a short opaque **login id**, the stream (sub or main), the start time and the peer address. The login id is the first 8 characters of the SHA-256 of the session token (`loginIDOf`); the cookie itself is never kept or shown. A session opened on the loopback listener has no login and is shown as **this PC (no login)**, never as a user name. The loopback and the HTTPS listener share one table, so the 24-session and 6-per-camera caps are now counted over both together.
- A **presence map** in the sign-in service notes, per login id, the time, client address and class (LAN, tailnet or remote) of the last `GET /api/status` (every open page, every 5 s) or `GET /api/live` (the Live page, every 10 s) that passed the session gate. It is a map write under a mutex; it is not `Session.LastSeen`, which is still written to `sessions.json` at most every 10 minutes (`lastSeenGranularity`, unchanged). The map is lost when the web app restarts; every open page is back in it within 5 s. Peer addresses are kept in memory only (the sign-in address already goes to `auth.log`). The address and class a session was signed in from are stored with it in `sessions.json` (`createdFrom`, `createdNet`) and shown as **Signed in from**.

**States** (per login session, "active" = a page of that login polled in the last 60 s):

| State | Means |
|---|---|
| Watching | Active, and at least one live-view session of that login is open. The cameras are listed. |
| Online | Active, no live-view session (the dashboard or the footage browser is open). |
| Not online | Not active in the last 60 s, or not since the web app started. The last activity shown is the session file's, so it is good to about 10 minutes (marked `~`). |

A live-view session whose page went away without closing it (a crashed tab, a phone that lost power) is hidden from the list within a minute, because its login stops polling; it keeps its slot until the one-hour limit. A session on the loopback listener has no login to poll with, so it counts as watching while the page names it in its list poll, at most every 30 s.

**Viewing for more than an hour.** A live-view entry still ends one hour after it was opened (`liveSessionTTL`, unchanged, so a lost entry cannot hold a slot longer). The Live page therefore names the sessions it still holds in the poll it already makes: `GET /api/live?open=<id>,<id>`. The web app pushes only those entries' expiry forward, and only entries opened by the same login. An id the page no longer knows is not named and expires at the hour.

**The route.** `GET /api/admin/sessions` (admin class, read-only, also open on a view-only HTTPS listener; a viewer and every remote peer get 403, as for any admin route). It answers `signedIn` (login id, user, role, since, last activity, `precise`, online, state, cameras, peer, network `lan`, `tailnet` or `remote`) and `watching` (one row per login and camera: user, camera, streams, count, earliest start, peer, network `lan`, `tailnet`, `remote` or `local`), both in a stable order (user, then time or camera, then login id). It holds no cookie, no token hash and no password.

**In the page.** Every admin, also on a view-only HTTPS listener, sees a **Who's online** section on the Dashboard (who is online or watching, where from, and how many are signed in but not online) with the bandwidth figures described under [How much video the viewers receive](#how-much-video-the-viewers-receive). The Admin tab, where it is shown, has the full table (user, role, state, where, signed in, last activity, and an **End** button) and the watching table. A viewer and a remote peer get no section: the server refuses them the route.

**On the command line.** `holocron user sessions [--json]` prints the same two lists and the bandwidth figures. "Watching" lives in the running web app's memory, so the command asks the app on its loopback listener (`web.listen`, no login there), as `holocron doctor` and `holocron open` do; it opens no credential file and sends none. When the app is not running it says so ("web app: not answering at ...") and exits 1; with `--json` the answer is `{"running": false, "reason": ...}`. If the loopback listener demands a token (`CAMUI_TOKEN`) the command says that it cannot ask.

**Ending one session.** The **End** button of a row, or `holocron user sessions --end <loginId>` (the `ID` column, or a unique start of it), ends that one login session and the live views it opened; the same user's other sessions and your own stay (a password change ends all of a user's sessions). `POST /api/admin/sessions/end {"loginId": "..."}` is admin class and is also open on a view-only HTTPS listener, because it only takes access away; an unknown id answers 404 and an id that fits two sessions 409, and ends nothing. It is recorded as the audited action `web.admin.sessions.end`.

**Not shown, on purpose.** Device names and the browser's user agent (nothing collects them), and history. `auth.log` and the `web.live.create` records remain the history.

#### How much video the viewers receive

Live video goes from MediaMTX straight to each browser, so Holocron never sees the bytes (and MediaMTX's API stays off). Each page measures its own: once per status check-in (`GET /api/status`, every 5 s, the poll every open page already makes) `live.js` adds up `bytesReceived` of the `inbound-rtp` stats of the page's live connections (one `getStats()` per connection, no new request or timer), turns the bytes since the previous check-in into a rate, and the check-in carries three more query parameters: `pg` (a random id of the page, so two tabs of one login are two pages), `bw` (the rate in bits per second) and `bwb` (the bytes since the previous check-in), both unsigned integers. Bytes of a check-in that failed stay owed to the next one. A connection closed between two samples takes its last seconds with it, so a total reads slightly low, never high.

- **On the Live tab** a subtle chip next to the camera count shows the page's own current rate (for example `1.8 Mb/s`) while video plays, for every signed-in user, a viewer and a remote peer included. It shows the rate only, no total, and is hidden when nothing plays and in fullscreen.
- **In Holocron** (`internal/web/bandwidth.go`) the live table keeps, in memory only: the latest rate of each page with its time, and running byte totals. The current combined rate is the sum of the rates received in the last 15 s (a closed or silent page drops out by itself); the total counts every reported byte since the web app last started and is lost at a restart. A report is counted as **home network** (a LAN client, or the PC itself on the loopback listener), **tailnet** (a Tailscale client: `100.64.0.0/10` or `fd7a:115c:a1e0::/48`) or **internet** by how its check-in arrived: the same class of the client (`authService.netClass`) that makes a remote login viewing-only. Behind a [trusted proxy](#behind-a-reverse-proxy-or-a-tunnel) the class is the real client's, so someone watching over 5G through `tailscale serve` is counted as tailnet, not as home. Nothing is written to disk, no connection is opened and no timer runs; the page map holds at most 256 pages.
- **Reports are not trusted.** A report is ignored whole (the status answer is unaffected) and counted as "implausible" when `pg` is not 8 to 32 hex digits, `bw` or `bwb` is missing, negative, not an integer or past 64 bits, `bw` is above 1 Gbit/s, or `bwb` is more than 1 Gbit/s allows for the time since that page's previous report (at least 5 s, at most 120 s; a page's first report counts as 120 s). A page that reports falsely can only skew the figures it contributes, within those limits.
- **Who sees it.** The aggregate (`bandwidth` in `GET /api/admin/sessions`: `currentBps`, `homeBps`, `tailnetBps`, `internetBps`, `viewers`, `totalBytes`, `homeBytes`, `tailnetBytes`, `internetBytes`, `since`, `rejectedReports`) is part of the admin route and as admin-only as the rest of it. The Dashboard shows it to admins (current rate, home, tailnet and internet split, total since start) and `holocron user sessions` prints it (`--json` includes it). A viewer's page shows only its own chip.
- **Limits.** Only pages that are open and report count: recording traffic, a viewer on another program (VLC, a phone app) and a page whose browser is frozen are not in it, and a hidden tab that the browser slows to one check-in a minute may drop out of the current rate between check-ins.

#### Cost of the online list

Reasoned from the code, not measured on a Raspberry Pi 4: one map write per page poll (microseconds), five fields more per live-view entry, and for an admin who has the page open one request every 15 s (the Dashboard section and the Admin tab share it, and it pauses while the page is hidden) that walks a few dozen rows. No new disk write, timer, goroutine or poll, and nothing in the recording path (`internal/relay`, `internal/app` and `internal/host` do not import `internal/web`).

### The certificate authority

The first start with `web.tlsListen` set (or `holocron tls ca`) creates a local CA (ECDSA P-256, valid 10 years) and the server certificate it signs (`internal/web/tlsca.go`).

- **The CA is name-constrained**: it can vouch only for `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `127.0.0.0/8` and the names `localhost`, `.lan`, `.local`, `.home.arpa`, `.internal`. A leaked CA key cannot vouch for a public website.
- **The server certificate lasts 390 days** and is replaced when it is within 30 days of expiry or when the names it must cover change; devices keep trusting the CA. A running listener renews it too. An expired CA is a start error that tells you to delete the TLS folder.
- Only the CA **certificate** is ever served (`GET /api/tls/ca.crt`, to a signed-in user, as `ipcctv-local-ca.crt`; 404 on the loopback listener). `GET /api/tls/info` gives the fingerprint, subject, expiry and the read-only flag, on the HTTPS listener only.
- Key files are written through a temporary file restricted to the owner (on Windows with `icacls`, `fileperm_windows.go`).

| Command | Does |
|---|---|
| `holocron tls ca [--json]` | Prints the CA file, name, expiry, SHA-256 fingerprint and install steps; creates the CA when absent. |
| `holocron tls ca --remote [--json]` | The same for the remote CA of `web.remoteHost` ([below](#reaching-holocron-from-outside-the-home-network)); fails when `web.remoteHost` is not set. |
| `holocron tls print [--out FILE]` | Writes the CA certificate (never a key) to standard output or a file; fails when there is no CA yet. |
| `holocron tls rotate --yes` | Deletes the certificate and key files, the remote CA's included (anything else in the folder is left alone). A fresh pair is made at the next web start and every device must reinstall the CA. |

**Install the CA once per device, in this order.** The download needs a session: (1) open `https://192.168.1.50:8443/` on the device and click through the one certificate warning, (2) sign in, (3) open the **Phone** tab and download the certificate, (4) check that the fingerprint the device shows equals the one on the page or from `holocron tls ca`, (5) install it, (6) reopen the page: no warning any more.

- **iPhone (not tested with Holocron):** open the file, install it under Settings > General > VPN & Device Management, then turn it on under Settings > General > About > Certificate Trust Settings.
- **Android:** Settings > Security > Install a certificate > CA certificate.
- **Windows:** double-click the file > Install > Trusted Root Certification Authorities.

(Steps as printed by `holocron tls ca`; not walked through on a device for this document.)

**Rotate or revoke.** `holocron tls rotate --yes`, then `holocron restart --detach`; `holocron tls ca` shows the new fingerprint; remove the old CA from each device and install the new one. The Admin tab does the same after you type `ROTATE`; until the web app restarts the LAN listener keeps the old certificate. To cut one person off, change their password (`holocron user passwd`) or remove them (`holocron user remove`); there is no per-device list to end sessions from (who is signed in now is under [Who is online](#who-is-online-and-who-is-watching)).

**Windows Firewall** (Holocron applies none; documented-only, `UNVERIFIED`; Windows filters by program and `holocron.exe` is the program that listens). From an elevated PowerShell, adjusting the path and port:

```powershell
New-NetFirewallRule -DisplayName 'Holocron web HTTPS (TCP 8443)' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 8443 -Program '<path to holocron.exe>' -Profile Private -RemoteAddress LocalSubnet
Remove-NetFirewallRule -DisplayName 'Holocron web HTTPS (TCP 8443)'   # to take it away again
```

The video needs the media settings and UDP rule from [Live view on the LAN](#live-view-on-the-lan-media-firewall-and-stuck-tiles).

**Threat note.** The sign-in and HTTPS keep other devices out and the traffic private on the LAN. With the view-only default, a lost phone or a guessed password can watch but cannot stop recording or reconfigure anything; with `tlsReadOnly` off, a signed-in admin has full control. Anyone who can read `web.tlsDir` can read the private keys; anyone who can read `web.authDir` can read the password hashes. Both folders are restricted to the owner; do not copy them. Exposing the web app to the internet is out of scope: the project plan puts a private overlay (WireGuard or Tailscale) before any such step (`tasks/holocron/todo.md`, P50). See [limitations.md](limitations.md).

## Reaching Holocron from outside the home network

Off by default. Setting `web.remoteHost` in `holocron.config.json` to the public DNS name of the home connection (a dynamic-DNS name such as `remote.example.org`; it follows a changing home IP, Holocron never looks the name up) lets the HTTPS login listener answer to that name too, for a phone on mobile data. Remote access is **viewer-only**: it watches, it never changes anything. It needs `web.tlsListen`; `holocron config validate` and `holocron doctor` say so when it is missing.

**Threat model in plain words.** Forwarding a router port exposes a sign-in page to the whole internet: anyone can reach it and try passwords. What protects the house is a strong password, the sign-in throttling below, and the cap that makes every remote session a viewer, so a guessed password or a stolen phone can watch the cameras but cannot stop recording, change settings, manage users or read the camera login. The loopback page (`127.0.0.1:8787`) has no login and treats every caller as an admin: it is never part of remote access, nothing forwards to it, and its port must never be forwarded.

**Who counts as remote.** A request is remote when its client address is public: not loopback, not private (`10/8`, `172.16/12`, `192.168/16`, IPv6 `fc00::/7`), not link-local, not carrier-grade NAT (`100.64.0.0/10`, which is [a tailnet's own class](#behind-a-reverse-proxy-or-a-tunnel), not remote). The client address is the TCP peer address, the address the connection actually came from. No header decides it, and the Host header (which a caller writes freely) cannot make a remote request local. The one exception is opt-in and pinned to a single address: with `web.trustedProxy` set, a connection that comes from exactly that address (your own reverse proxy) is classified by the `X-Forwarded-For` the proxy passes on, and a connection from any other address has the header ignored ([Behind a reverse proxy or a tunnel](#behind-a-reverse-proxy-or-a-tunnel)). A client whose IPv6 address is in the same /64 as a global IPv6 address on one of this PC's own network interfaces is home too (a phone on the home Wi-Fi that uses the PC's global IPv6 address), read from the interfaces with no setting. With `web.remoteHost` empty, any other public client is refused with 403. A router port-forward keeps the caller's public source address, so a phone on 5G is remote. A device at home that uses the public name through the router's hairpin NAT arrives from a private address and keeps LAN behaviour. Behind a reverse proxy or tunnel with `web.trustedProxy` left empty, every request arrives from the proxy's address and is classified as that address (home): set the key to see the real clients.

**What a remote request gets** (all in `internal/web/remote.go` and the session gate):

- Its Host must be `web.remoteHost` (any case, any port); a public peer naming the LAN address or anything else gets 403.
- Its effective role is **viewer** whatever the account: admin routes answer 403, the Admin and Settings tabs do not appear, and the view-only allow-list applies even with `-tls-readonly false`. It sees Dashboard, Live, Footage and Phone like a viewer on the LAN; live video plays from outside only once it is set up ([Live video from outside the home network](#live-video-from-outside-the-home-network)).
- Sign-in: the LAN limits stay (10 attempts a minute per address with 5 banked, and the per-name lockout of [Signing in on the LAN](#signing-in-on-the-lan-users-sessions-and-brute-force-protection)), plus a stricter remote bucket of **2 attempts a minute per address, 3 banked**; an IPv6 `/64` counts as one address. Three quick tries cover a mistyped password; after that one address gets one guess every 30 seconds.
- Sessions from outside end after **12 hours without use or 7 days** after sign-in, whichever comes first (LAN: 7 days idle, 30 days). A LAN session that a phone carries outside is held to the same remote limits.
- Answers carry `Strict-Transport-Security: max-age=86400` (no `includeSubDomains`, no `preload`), `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff` and, on the API, `Cache-Control: no-store`. The cookie is `Secure`, `HttpOnly`, `SameSite=Strict`.
- Every sign-in attempt is recorded in `auth.log` with the peer address and the result (never a password or a token), and every refusal by the remote cap is an `access.denied` audit record with the peer address. The web role logs `remote access on for <name>, viewer-only` when it starts.

**The certificate: a second CA for the one name.** The LAN CA is name-constrained to private addresses and names, so it cannot vouch for a public name, and adding one to its server certificate would make every verifier that enforces name constraints (Go, Chrome 112 and later) reject the certificate for the LAN address too. So while `web.remoteHost` is set, Holocron keeps a **second, separate local CA** in the TLS folder, the remote CA (`ca-remote.crt`, its key `ca-remote.key` protected like `ca.key`), and a server certificate from it (`leaf-remote.crt`, `leaf-remote.key`):

- The remote CA carries a **critical name constraint that permits exactly `web.remoteHost`** and excludes every IP address (`0.0.0.0/0`, `::/0`); e-mail and URI names are permitted only under the reserved name `invalid`, so none can verify. A leaked remote CA key therefore cannot vouch for your bank, for the LAN address or for any other name. One subtlety of the standard (RFC 5280): a DNS name constraint also permits names **under** it, so `cam.remote.example.org` would verify too; Holocron itself never issues such a certificate. It is a CA with path length 0 that only signs certificates, valid 10 years like the LAN CA (re-installing on each phone is the costly part).
- Its server certificate names `web.remoteHost` only, is valid 199 days and is renewed automatically at start or by the running listener when under 30 days remain; the phone trusts the CA, so renewals need nothing on the phone.
- The listener picks the certificate by the name the phone asks for (SNI): `web.remoteHost` (any case) gets the remote certificate; the LAN address, `localhost`, no name or any other name get the LAN certificate, unchanged.
- **Install it on the phone only while it is on the home network.** Open the page on the LAN address, sign in, open the **Phone** tab: below the LAN CA it offers "Reach this PC from outside the home" with the remote CA's fingerprint and download ("Install this ONLY while on your home network; it lets this phone trust remote.example.org and nothing else"). `holocron tls ca --remote` prints the file, the same SHA-256 fingerprint and the install steps; compare the fingerprint the phone shows with it before trusting the certificate. Install and enable it exactly like the LAN CA (iPhone: install the profile, then turn it on under Certificate Trust Settings). The CA files and fingerprints are never served over the public name: a request from a public address gets 404 for `GET /api/tls/ca.crt` (both CAs) and `GET /api/tls/info`, so a remote session has no Phone tab. A CA fetched over the internet could be an attacker's; that is why the first trust happens at home.
- **When the dynamic-DNS name changes**, set the new `web.remoteHost` and restart: the old remote CA, its key and its server certificate are **deleted** (the old key can sign nothing more) and a new remote CA is made, logged as a warning. Every phone must install the new CA (and should remove the old one). `holocron doctor` says so as soon as the configuration names a host the remote CA was not made for. When `web.remoteHost` is removed, the remote files stay in the folder but are no longer served; `holocron tls rotate --yes` deletes them with the LAN CA.
- `holocron doctor --group web` checks it all under `web.remote`: the remote CA is present and constrained to exactly the host (critical), its fingerprint, the server certificate names exactly the host and its days to expiry (warning under 30), and that both remote keys are protected like the LAN CA key. Each warning names the command that fixes it.

Lifetime rules checked on 29 Oct 2026: Apple's limit of 398 days applies only to certificates from roots preinstalled in its systems and "will not affect certificates issued from user-added or administrator-added Root CAs" (support.apple.com/en-us/102028, CONFIRMED by reading it). The CA/Browser Forum maximum for public certificates is 200 days from 15 March 2026; whether Apple applies it or other limits to user-added roots is UNVERIFIED, and field reports show iOS refusing private certificates valid for years; 199 days stays inside every one of these limits. Whether iOS enforces the e-mail and URI parts of the name constraint is UNVERIFIED (Go, curl/OpenSSL and the tests do).

**Live video** needs a separate UDP media port and the opt-in `LiveAdvertiseRemoteHost`: [Live video from outside the home network](#live-video-from-outside-the-home-network). Without it the Live tab does not play from outside.

**Setting it up.**

1. Get a dynamic-DNS name for the home connection (the router or the DDNS provider's client keeps it pointed at the changing IP).
2. Create a dedicated viewer account with a long password: `holocron user add NAME --role viewer` (the password is read from standard input). An admin signing in from outside is capped to viewer anyway; without any viewer account `holocron doctor` warns.
3. Set `web.tlsListen` (for example `192.168.1.50:8443`) and `web.remoteHost` (for example `remote.example.org`) in `holocron.config.json`, then `holocron config validate` and `holocron restart --detach`.
4. With the phone on the home Wi-Fi, install the remote CA from the Phone tab and compare its fingerprint with `holocron tls ca --remote` (see the certificate above).
5. On the router, forward **one** TCP port of your choice (for example WAN 48443) to the `web.tlsListen` address and port. Do **not** forward 8787 (the loopback page). The media UDP port is forwarded only for [live video from outside](#live-video-from-outside-the-home-network).
6. `holocron status` shows `remote access: on (viewer-only) for remote.example.org`; `holocron doctor --group web` lists the policy, the accounts, the remote CA and its fingerprint, the remote server certificate and, when 20 or more remote sign-ins failed or were locked in 24 hours, the counts and the top three addresses.

To switch it off, remove `web.remoteHost`, restart, and delete the router's port-forward.

**The alternative: a VPN.** A VPN into the home network (WireGuard on the router, or a mesh VPN such as Tailscale) exposes no sign-in page to the internet at all: the phone joins the LAN and uses the normal LAN address, the CA it already trusts, and live video works as at home. It is the safer choice when the router or the phone supports it; remote access is for when it does not. If the VPN reaches Holocron through a reverse proxy on the Pi (for example `tailscale serve` in front of nginx), see [Behind a reverse proxy or a tunnel](#behind-a-reverse-proxy-or-a-tunnel) so that Holocron can tell those visitors from the home network.

## Behind a reverse proxy or a tunnel

Off by default. A reverse proxy on the Pi (nginx, Caddy, `tailscale serve`) that forwards to the HTTPS listener connects to it from the Pi itself, so Holocron sees one address for every visitor, whether they are on the sofa or on 5G through a tailnet. Without the setting below that is all it can do: every visit is classified as that one (private) address, "Who's online" labels it `lan`, the bandwidth figures count it as home, the sign-in throttle and `auth.log` see a single client.

Set **`web.trustedProxy`** to the one address the proxy connects *from* and Holocron reads the real client from the proxy:

```
holocron config set web.trustedProxy 127.0.0.2
holocron restart --detach
```

The value is read when the web app starts (a restart applies it; `holocron config set` prints the reminder). It must be one IP address literal that is loopback or private (`10/8`, `172.16/12`, `192.168/16`, IPv6 `fc00::/7`, `127.0.0.0/8`, `::1`). A host name, a wildcard, a CIDR range, a port, a zone, `0.0.0.0` and any public, link-local or `100.64.0.0/10` address are refused with a message, and the file is left as it was. Empty (the default) is off: Holocron then behaves exactly as before and never reads a forwarding header. `holocron status` and `holocron doctor --group web` (`web.proxy`) show the setting when it is on.

**The rule** (`internal/web/clientaddr.go`, the one place the header is read):

- A request whose TCP peer is **exactly** the trusted address has its client address taken from the **right-most** entry of `X-Forwarded-For` (several header lines count as one list, in order). Every other peer has the header ignored, so a LAN device, a tailnet device that reaches the listener directly or a public caller can write any header it likes and nothing changes.
- Why the right-most entry: the entries to its left can have been written by the caller before the first proxy saw it; only the last was written or passed through by the proxy this setting trusts. `tailscale serve` sets the header to exactly the caller's tailnet address and removes any copy the caller sent, so there is a single entry. If a proxy in the chain appends its own peer (nginx's `$proxy_add_x_forwarded_for`), the right-most entry is that proxy's peer address instead, a loopback or private address, and the visit is labelled `lan`: the wrong label, never a more trusted one. Leave nginx's default (it passes the header through unchanged) and do not add `proxy_set_header X-Forwarded-For`.
- A header that is missing, empty, has an empty or non-address right-most entry (`unknown`, a host name, an `ip:port`, a zone, a trailing comma) or is longer than 4 KiB is treated as absent. The client is then the proxy's own address, which is private, so the class is `lan`. The fallback is never a more trusted class than the proxy itself.

**The classes** (`authService.netClass`), from the client address, whatever way it arrived:

| Class | Client address | Granted |
|---|---|---|
| `tailnet` | `100.64.0.0/10`, `fd7a:115c:a1e0::/48` (Tailscale) | What the LAN is granted, today: sign-in required, the account's own role, `tlsReadOnly` as on the LAN. Only the label, the bandwidth bucket and the log lines are new. A tailnet device that reaches the HTTPS listener directly (a subnet route, say) is `tailnet` too, with no setting. |
| `lan` | loopback, private, link-local, anything else not below | Unchanged. |
| `remote` | public (or unparseable) | The [remote restrictions](#reaching-holocron-from-outside-the-home-network): viewer-only, view-only allow-list, the stricter 2-a-minute sign-in bucket, 12-hour and 7-day sessions. |

A public client behind the trusted proxy is `remote` even when `web.remoteHost` is empty (it never gets LAN rights). The Host rule of remote access is unchanged: it must name `web.remoteHost`, so with remote access off such a client is refused (403), and with it on the proxy must pass that Host on for it. A proxy that rewrites Host (as in the how-to below) is meant for tailnet visitors, who are never public.

**Where the real client shows.** "Who's online" on the Dashboard and the Admin tab and `holocron user sessions [--json]` show `tailnet`, `lan` or `remote` and the real address; the bandwidth block has three buckets, home network, tailnet and internet (`homeBps`, `tailnetBps`, `internetBps` and the matching byte totals); the sign-in throttle (per address) and the remote bucket are per real client; `auth.log`, the audit records (`from=`) and the live-view table hold the real address; the sign-in failure counts of `holocron doctor` are split into home, tailnet and internet. The lockout is per name and network class.

### How-to: `tailscale serve` in front of nginx in front of Holocron

The setup: `tailscale serve` publishes `https://<host>.<tailnet>.ts.net` to your tailnet only and proxies to nginx on `127.0.0.1:18443`; nginx proxies to Holocron's HTTPS listener `https://192.168.1.50:8443` and rewrites Host and Origin to that address (Holocron only accepts its own address as Host; the Host and Origin guard is unchanged by `web.trustedProxy`). To tell tailnet visitors apart:

1. Give nginx a dedicated source address for its connections to Holocron, in the `location` that has the `proxy_pass`:

   ```nginx
   location / {
       proxy_pass https://192.168.1.50:8443;
       proxy_bind 127.0.0.2;                     # the address Holocron will trust
       proxy_set_header Host 192.168.1.50:8443;
       # Do not set X-Forwarded-For: nginx then passes through the value tailscale serve set.
       # (the rest of your proxy settings: Origin, Upgrade/Connection, proxy_ssl_verify, timeouts)
   }
   ```

   Reload nginx. From now on every visit through the tailnet reaches Holocron from `127.0.0.2`; visits from the home network still arrive as themselves.
2. Tell Holocron: `holocron config set web.trustedProxy 127.0.0.2`, then `holocron restart --detach`.
3. Check: open Holocron through the tailnet address and look at "Who's online" (it shows `tailnet 100.x.y.z`), or run `holocron user sessions`; `holocron doctor --group web` lists `trusted proxy`. A wrong label is a sign the header is not what the rule expects: `holocron logs --component web` shows each sign-in with `from=` and `peer=`.

`tailscale serve` sets `X-Forwarded-For` to the tailnet address of the caller and removes any copy the caller sent (checked in the Tailscale source at `ipn/ipnlocal/serve.go`, not on the Pi). Nothing here changes how `tailscale serve` or nginx is set up beyond `proxy_bind`. If you use another proxy, the requirements are the same: it connects from one address that only it uses, and it hands Holocron the real client as the right-most `X-Forwarded-For` entry.

### Security notes

- **Only a pinned address is trusted, and only for this header.** The key names one address; a LAN device, a tailnet device or the internet cannot make a packet arrive from it, so none of them can have its header believed. There is no "trust the whole LAN" or "trust loopback" setting: wildcards and ranges are refused on purpose.
- **Why a dedicated address and not the Pi's own LAN address.** If nginx connected from `192.168.1.50` and you trusted that, every program on the Pi that can connect to the listener (any container on host networking, any other service) would be believed when it names a client, and a real LAN request from the Pi itself would be indistinguishable from the proxy's. With `proxy_bind 127.0.0.2;` the trusted address is one nobody else has reason to use. `holocron doctor` warns when `web.trustedProxy` equals the listener's own address.
- **What it does not defend against.** On Linux any local process may use any `127.x` address as a source address, so a program on the Pi can still connect from `127.0.0.2`. Such a program is already inside the trust boundary (the loopback page at `127.0.0.1:8787` has no login and treats every caller as an admin). The setting does not widen that.
- **The header is only as good as the proxy.** Trust the right-most entry only if the proxy writes it from the real connection. `tailscale serve` does; a proxy that copies a client-supplied header into the last position would let a client name itself. Public exposure through a proxy such as Tailscale Funnel is not what this is for: a public client is `remote`, but the setup around it (Host rewrite, certificate) is not supported.
- **A tailnet client is not more restricted than a LAN client.** Anyone on your tailnet who can reach the proxy and has an account gets the account's role. Restrict the tailnet with Tailscale's ACLs and keep `tlsReadOnly` true unless you need control from there.
- **What is not covered.** Video (WebRTC media) does not go through the proxy: it needs its own path, [Live video from outside the home network](#live-video-from-outside-the-home-network) or a subnet route. This setting changes labels, buckets and logs, not what is allowed.

## Live video from outside the home network

Off by default; it builds on [remote access](#reaching-holocron-from-outside-the-home-network), which must already work (page, sign-in, remote CA). The page and the signalling travel through the HTTPS port as before; the **video** travels over UDP directly between the live instance and the phone. A phone outside the home therefore needs two things the LAN never did:

1. **A public address in the server's answer.** With `LiveAdvertiseRemoteHost: true` the live instance also offers `web.remoteHost` (the dynamic-DNS name) to browsers, on the media port of `LiveUdpAddress`. MediaMTX v1.21.2 looks the name up **at every session** (its `webrtcAdditionalHosts`; a name that does not resolve is skipped with a warning in the live log), so a new public IP needs no restart. Holocron itself never looks the name up, except `holocron doctor --deep`.
2. **A router rule for the media port**, besides the one for the web port:

| What to forward on the router | Protocol | External port | To (this PC) |
| --- | --- | --- | --- |
| web page and sign-in | TCP | any you choose, for example 48443 | the `web.tlsListen` address and port, for example `192.168.1.50:8443` |
| live video media | UDP | **the same number as the `LiveUdpAddress` port**, for example 8189 | this PC's LAN address, port of `LiveUdpAddress`, for example `192.168.1.50:8189` |

The external media port must equal the internal one: the address offered to the phone carries the `LiveUdpAddress` port, so the phone sends to that port of the public address.

**Configuration** (`holocron.config.json`; `LiveAdvertiseRemoteHost` is also editable with `holocron config set` and the Admin tab, and is refused unless both conditions hold):

```json
"LiveViewEnabled": true,
"LiveUdpAddress": "0.0.0.0:8189",
"LiveAdvertiseHosts": ["192.168.1.50"],
"LiveAdvertiseRemoteHost": true,
"web": { "tlsListen": "192.168.1.50:8443", "remoteHost": "remote.example.org" }
```

It needs `web.remoteHost` and a `LiveUdpAddress` beyond loopback (`0.0.0.0:<port>` or this PC's private IPv4 and port: a router cannot forward to `127.0.0.1`), which in turn needs `LiveAdvertiseHosts` ([Live view on the LAN](#live-view-on-the-lan-media-firewall-and-stuck-tiles)). Then `holocron config validate` and `holocron restart --detach` (the live configuration is written at start).

**Windows Firewall** (Holocron applies none; documented-only, `UNVERIFIED` on any machine in this review). The LAN rule above allows the media port from `LocalSubnet` only, so a phone outside is dropped. Add a second rule for the same program and port from any address (the PC's home network stays the Private profile, so `-Profile Private` is right), from an elevated PowerShell, adjusting the program path and port:

```powershell
New-NetFirewallRule -DisplayName 'Holocron live view media from outside (UDP 8189)' -Direction Inbound -Action Allow -Protocol UDP -LocalPort 8189 -Program 'C:\mediamtx\mediamtx.exe' -Profile Private -RemoteAddress Any
Remove-NetFirewallRule -DisplayName 'Holocron live view media from outside (UDP 8189)'   # to take it away again
```

**What the viewer sees.** The Live tab plays as on the LAN. A tile that does not connect says why; for a session from outside it says either "No public address offered for this outside connection. Run holocron doctor --deep on the PC (live.remote)." (the setting is off, or the name did not resolve on the PC) or "A public address was offered, but no video came. Check the router's UDP forward, the firewall and this network's UDP." (the address was offered and nothing arrived). **Copy diagnostics** shows `answer=[... public ...]` when the public address was offered.

**Checking it.** `holocron doctor --group live` has a `live.remote` line: a warning with the exact setting while remote access is on and the video is not offered, otherwise the router rule to make (UDP, external port equal to the `LiveUdpAddress` port, to this PC) and the firewall need. It cannot see the router and never says the rule exists. `holocron doctor --group live --deep` also resolves `web.remoteHost` on this PC (2 s) and prints the addresses, with a warning when it does not resolve or resolves to no public address (for example a router that answers its own DNS name with the LAN address).

**Limits.**

- The phone's network must let UDP out. There is **no TCP fallback and no TURN relay** in this release, so networks that block UDP (some corporate, hotel or guest Wi-Fi) get the page but no video; mobile data normally allows UDP.
- After the home's public IP changes, the new address is offered once the name resolves to it on this PC: the dynamic-DNS update plus the Windows DNS cache (the record's TTL) can delay that. How long is `UNVERIFIED`.
- A home behind carrier-grade NAT (no public IPv4 of its own) cannot forward ports, so neither the page nor the video can be reached from outside; a VPN is the way there.
- Privacy: no third-party server takes part. The phone learns the home's public address, which it already used to open the page.

To switch it off, set `LiveAdvertiseRemoteHost` to false, restart, and delete the router's UDP rule and the firewall rule.

## The Admin tab

Admins only; its markup and code are in `admin.js`, which only an admin receives (`GET /admin.js` is an admin route; the page everyone gets holds an empty placeholder). Not shown on a view-only HTTPS listener. Each section calls the same helper as the matching `holocron` command, as a `web.admin.*` action; changes and the reads that matter for security (user list, CA, camera-login status, autostart status) go to the audit stream. Passwords and the camera login are typed into password fields, sent once in a POST body and never read back.

| Section | Does | Command it shares |
|---|---|---|
| Health (first) | A badge (HEALTHY, DEGRADED, STARTING, BROKEN, NOT RUNNING; STARTING has no colour of its own yet and is drawn like NOT RUNNING), the time of the run, **Refresh**, "auto refresh every 30 s" (off by default), and a block per group (setup, recording, connections, live, web, storage, system) that is open when it holds a warn or fail; each check with its level, detail and, for warn and fail, the fix command with a Copy button. | `holocron doctor` |
| Who is online | Signed-in sessions (state, where, since, last activity) and who is watching which camera, from memory; the same list as the Dashboard's Who's online section and `holocron user sessions`. | `holocron user sessions` |
| Users | List (name, role, created, locked out), add, set a password, make admin or viewer, unlock, remove. | `holocron user add`, `passwd`, `role`, `remove`, `unlock` |
| Shared camera login | Stores the camera user name and password that every camera without [its own](#settings) uses; shows only "present" or "not set". A running system keeps the login its relay, live view and directly recorded cameras started with, so while Holocron runs the success note (a status live region) says "Restart needed" and names `holocron restart --detach` (this page has no restart control; Reload configuration does not re-read the login); with nothing running it says the login applies at the next start. Importing the old `camera_creds.xml` stays on the command line. | `holocron secret set`, `holocron secret import` |
| Settings keys | Every key of the `config set` allow-list with value, default, rule and whether it needs a restart; edit (validated first) and back to the default. | `holocron config set`, `holocron config unset` |
| Certificate authority | Fingerprint, download of the CA certificate, install steps, rotate after typing `ROTATE`. | `holocron tls ca`, `tls print`, `tls rotate` |
| Maintenance | A preview of the pruner (deletes nothing), the archive table, log levels (running and configured) with a run-time change, optionally saved. | `holocron prune --dry-run`, `holocron archive stats`, `holocron log level` |
| Autostart | Status and enable or disable; a checkbox to enable despite an enabled PowerShell-system task. Creating or removing the entry stays on the command line. | `holocron autostart status`, `autostart enable`, `autostart disable` |
| System (last) | **About this Holocron**: version, platform (OS/arch), Go version and "Recording since" (the supervisor's `StartedAt` from `status.json`, or "not running"), refreshed by every status poll; no path is shown. **Reload configuration** (`POST /api/admin/reload`, no confirmation): the supervisor re-reads `cameras.json` and `holocron.config.json` now; live view on or off applies at once, other changed settings still need a restart; 409 when the supervisor is not running. A **Danger zone** with **Stop Holocron...**: a dialog lists what stops (every camera's ffmpeg recorder, live view and the relay, and under `holocron up` the host and this page), that nothing is recorded until Holocron is started again, and how (`holocron up --detach`, signing in again when autostart is on, or the service manager); **Stop Holocron** enables only once `STOP` is typed (any case, spaces trimmed); the focus starts on Cancel and Escape cancels. It sends `POST /api/control` `{"scope":"all","action":"stop"}` (`POST /v1/stop`: cameras, then live view, then relay). When the server then stops answering, the page shows **Holocron has stopped** (when, why the page is gone, how to start it again, **Check again**; it reloads by itself when the server answers) instead of "This page cannot reach the web app". | the control API's `POST /v1/reload`; `holocron down` |

**Health.** `GET /api/admin/health[?group=recording,live]` answers `{"ok":true,"health":<the document of holocron doctor --json>,"checkedAt":<time>}`; an unknown group is 400 and the message names the valid ones. It runs the same check table as `holocron doctor` inside the web role; the page gives up after 20 s (`admin.js`). Per `internal/web/README.md` (documented-only) concurrent requests share one run and a run younger than 5 s is reused. It is a read-only poll: not audited, its records are DEBUG. The `environment` line describes the web app's own environment, not your terminal.

**On the command line only, on purpose:** `holocron secret import`, `holocron prune --now --yes`, `holocron install` and `holocron uninstall`, and `holocron up`, `down`, `restart` beyond the Dashboard's standalone Start and the Admin tab's Stop.

## Routes

`routeAccess` in `internal/web/access.go` is the authority; this table is a summary. "Public", "viewer", "admin" are as in [Roles](#roles-admins-and-viewers). On a view-only HTTPS listener only the allow-list described there passes (no change of state, no `/api/admin/*`).

| Verb and path | Who | Purpose |
|---|---|---|
| `GET /`, `/style.css` | viewer, public | The page and its style sheet |
| `GET /login`, `/login.js`, `POST /api/auth/login`, `GET /api/auth/me` | public | Sign-in page and calls (LAN) |
| `POST /api/auth/logout` | viewer | Sign out |
| `GET /setup`, `/setup.js`, `POST /api/auth/setup` | admin, loopback only, while no user exists | First user |
| `GET /api/status` | viewer | Redacted status for the Dashboard, plus `app` (the running build: `version`, `os`, `arch`, `go`) |
| `POST /api/control` | admin | Start or stop (`scope` all, recorder, dashboard; `action` start, stop) |
| `POST /api/cameras/{name}/record` | admin | Record on or off |
| `POST /api/acknowledge` | admin | Dismiss a persistent notice |
| `POST /api/admin/reload` | admin | Reload the configuration (Admin > System; `web.admin.reload`, audited) |
| `GET`, `PUT /api/cameras` | admin | Read or replace the camera list |
| `GET`, `PUT /api/config` | admin | Read or write the four Settings keys |
| `GET /api/footage`, `/api/clip` | viewer | Footage index; one clip as fragmented MP4 |
| `GET /api/live[?open=id,id]`, `POST /api/live/{camera}/whep`, `DELETE /api/live/session/{id}` | viewer | Live view; `open` names the sessions the page still holds so their one-hour limit is pushed forward |
| `GET /api/admin/sessions` | admin, also on a view-only listener | Who is signed in and watching ([Who is online](#who-is-online-and-who-is-watching)) |
| `GET /api/tls/ca.crt` (`?ca=remote`), `/api/tls/info` | viewer, HTTPS listener only, 404 to a remote peer | CA certificate (or the remote CA) and the fingerprints |
| `GET /admin.js` | admin | The Admin tab's code |
| `/api/admin/config` (GET), `/config/set`, `/config/unset` (POST) | admin | Settings keys |
| `/api/admin/users` (GET), `/users/add`, `/users/password`, `/users/role`, `/users/remove`, `/users/unlock` (POST) | admin | Users |
| `/api/admin/camera-login` (GET, POST) | admin | Camera login |
| `/api/admin/tls` (GET), `/tls/ca.crt` (GET), `/tls/rotate` (POST) | admin | Certificate authority |
| `/api/admin/prune`, `/archive`, `/log`, `/autostart`, `/health` (GET); `/log/level`, `/autostart` (POST) | admin | Maintenance, autostart, health |
