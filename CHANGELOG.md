# Changelog

All notable changes to Holocron are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). How a release is made: [docs/releasing.md](docs/releasing.md).

## Versioning policy

A version is `MAJOR.MINOR.PATCH`, tagged `vMAJOR.MINOR.PATCH`. The public interface that the version number speaks for is:

- **The command line**: the `holocron` subcommands, their flags and arguments, and their exit codes ([cmd/holocron/README.md](cmd/holocron/README.md)).
- **The configuration**: the keys of `holocron.config.json` and `cameras.json`, their types, defaults and rules ([internal/config/KEYS.md](internal/config/KEYS.md)).
- **`status.json`**: its `Schema` number (today 1, `internal/status/status.schema.json`) and the fields that schema defines.
- **The archive layout**: where segments are written and filed, `<root>/<Camera>/` and `<root>/<Camera>/YYYY-MM-DD/` (decision D20), and the segment file names.
- **The HTTP API**: the routes of the web app (`/api/...`) and the supervisor's control API ([internal/web/README.md](internal/web/README.md), [internal/ctlapi/README.md](internal/ctlapi/README.md)).
- **The release archives**: their names and what each one contains.

**MAJOR** for a change that can break a working installation or a client of the above: a removed or renamed command, flag or configuration key, a changed default that changes what is recorded or deleted, a new `status.json` `Schema` number, a change to the archive layout that needs `holocron archive migrate` or a similar step, a removed or incompatibly changed HTTP route, or a renamed or restructured release archive. **MINOR** for an addition that leaves every existing use working: a new command, flag, key, field or route. **PATCH** for a fix that changes no interface. A version with a suffix (`v1.1.0-rc.1`) is a pre-release. Go packages under `internal/` are not a public interface.

## [Unreleased]

### Added

- `build-holocron.sh` options for developers: `--pull`, `--target os/arch` and `--all` (into `dist/`), `--skip-tests`, and `--deploy-pi user@host` to install the `linux/arm64` build on a Raspberry Pi over ssh with a rollback copy ([docs/development.md](docs/development.md#update-the-pi)). With no option it behaves as before.
- Find cameras from the web app: **Discover** in the Settings tab (admins only, not on a view-only address) runs the scan of `holocron cam discover`, offers **Add** for each new device (the camera row opens prefilled, with its login fields), **Fix address** for each moved camera and **Save hardware addresses**. `cam discover --json` devices that are new carry a `suggested` name.
- Each camera can have its own user name and password: set them in the Settings tab's camera list (admins only; the fields are write-only and each row says "Own login set" or "Uses the shared login") or with `holocron cam set <name> --login` (two lines of standard input); `--shared-login` or **Use the shared login** goes back. A camera without its own login uses the shared one (`camera.user`, `camera.password` or the environment variables) as before. The logins are kept only in the secrets store, as `camera.<key>.user` and `camera.<key>.password`, never in `cameras.json`; renaming a camera moves its login and removing it deletes it. A running system needs `holocron restart --detach` to use a changed login. `holocron cam show` says which login a camera uses and `holocron doctor` reports cameras with their own login, half-stored ones and logins of no camera.
- A **last sign-in** column in `holocron user list` and the Admin users table (`never` when none is recorded; `lastSignIn` in `user list --json` and `GET /api/admin/users`). Sign-ins are recorded from this version on.
- `holocron doctor` warns (`web.listen`) when `web.listen` is not loopback, because the token mode there is plain HTTP.
- Two alerts from the web app, on the channels you already enable (log, desktop, event log, push, webhook): `140` when a user name is locked out after repeated failed sign-ins (once per episode and name) and `141` when an account (any role) is created, or an account is made an admin, from the Admin tab (with the acting user and client address). See [docs/alerts.md](docs/alerts.md).
- Opt-in alert `142`: set `alerts.newNetwork` to `true` (default `false`) and a sign-in session used from a new address raises it on your alert channels, naming the user, the new address and its network class and where the session was opened; at most one per session and network class. The session is never ended and the `auth.log` line is written either way. See [docs/alerts.md](docs/alerts.md).
- End one login session without touching the user's others: an **End** button in Admin > Who is online, `holocron user sessions --end <loginId>` and `POST /api/admin/sessions/end`. The session and the live views it opened end at once. It is admin only and is also allowed on the default view-only HTTPS listener, because it only takes access away. `holocron user sessions` now prints an `ID` column.

### Security

- The HTTPS listener now gives a whole request, body included, 30 seconds, so a client that sends slowly cannot hold a connection. Responses are not limited: live view and long downloads are unaffected.
- A public client that reaches the HTTPS listener while `web.remoteHost` is empty is now refused with 403 (it used to be treated as a LAN client, with admin rights and 30-day sessions); the port forward only works once remote access is configured. A client in the same IPv6 /64 as a global IPv6 address of this PC's own interfaces still counts as home.
- The sign-in lockout is now kept per user name and network class (home network, tailnet, internet) instead of per name alone, so someone on the internet who knows the owner's name can no longer keep the owner locked out of signing in at home. Failures in one class never lock another; `holocron user unlock` clears every class.
- `RelayBase` and `RelayApiBase` must now name a loopback address (`127.0.0.1`, `::1`, `localhost`) unless `RelayExternal` is true; `holocron config validate` refuses anything else, because the relay Holocron generates lets anyone who can reach it read every camera without a login.
- Live view: one login can hold at most 8 live sessions, so one viewer can no longer take every slot, and `DELETE /api/live/session/{id}` ends only the caller's own session (an admin, and the loopback page, may end any; another login's session is 404) ([docs/ui.md](docs/ui.md)).
- `GET /api/clip` now runs at most 3 ffmpeg remuxes at once, and 2 per signed-in account; a request over either cap is answered `429` with `Retry-After`. Before, any viewer could start unlimited remuxes that competed with the recorders for CPU and memory.

### Fixed

- `holocron doctor` words its remote-video, remote-access and trusted-proxy lines for the platform it runs on: Windows Firewall and "this PC" only on Windows; on Linux and macOS "the host firewall (if one is enabled, e.g. ufw or nftables)" and "this machine".
- `auth.log` now records account changes made in the web page with the client's address and a distinct event (`user-add`, `password`, `role-<role>`, `remove`); before, they were written as `ip=local event=set-password`, the same as a command-line change, which keeps `ip=local`.

- A session now remembers the address and network it was signed in from, and `auth.log` gets one `event=session result=new-address` line (also a WARN in the console log) the first time that session is used from another address. The session stays valid, because phones move between the home network and the tailnet all day. Who's online shows a "Signed in from" column.

## [1.8.0] - 2026-11-06

Holocron can now tell tailnet visitors from the home network when it sits behind a reverse proxy such as nginx with `tailscale serve`. The new setting is **off by default**, so nothing changes until you turn it on.

**After upgrading, to use it:** run `holocron config set web.trustedProxy <proxy address>` (the one loopback or private address the proxy connects from, for example `127.0.0.2`), then restart with `holocron restart --detach`; the key is read when the web app starts. The how-to, with the nginx `proxy_bind 127.0.0.2;` line, is in [docs/ui.md](docs/ui.md#behind-a-reverse-proxy-or-a-tunnel). Without the setting, only the Tailscale relabelling below applies.

### Added

- `web.trustedProxy`, an opt-in key (empty and off by default) that names the one loopback or private address your reverse proxy or tunnel connects from. A connection from exactly that address has its client read from the right-most `X-Forwarded-For` entry; a connection from any other address has the header ignored. Host names, wildcards, CIDR ranges, ports and public addresses are refused. A missing or malformed header falls back to the proxy's own address, never to a more trusted class.
- A `tailnet` class for Tailscale addresses (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`), from any source. It is granted what the LAN is granted (sign-in, the account's role, `tlsReadOnly` as on the LAN); it is a label, a bandwidth bucket and a log field. It shows in Who's online (Dashboard and Admin), in `holocron user sessions [--json]` and in the bandwidth block, which now has three buckets: home network, tailnet and internet (`tailnetBps` and `tailnetBytes` in `GET /api/admin/sessions`, and a Tailnet tile on the Dashboard).
- Behind the trusted proxy, the sign-in throttle, `auth.log`, the audit records, the live-view table and Who's online work per real client instead of one shared proxy address, and a public client behind it gets the remote restrictions (viewer-only, stricter sign-in bucket, short sessions; it is refused when remote access is off). `holocron doctor --group web` has a `web.proxy` line and `holocron status` a `trusted proxy` line when the key is set; the doctor's sign-in failure counts include the tailnet. The security notes are in [docs/ui.md](docs/ui.md#behind-a-reverse-proxy-or-a-tunnel).

### Changed

- A Tailscale address (`100.64.0.0/10`) is now labelled `tailnet` instead of `lan` in Who's online and counted in its own bandwidth bucket instead of home. What it is allowed to do is unchanged. The `holocron doctor` remote-access line shows `(LAN: n, tailnet: n)` and `holocron user sessions` prints the tailnet figures.

## [1.7.0] - 2026-11-05

### Added

- Bandwidth on the Live tab: a subtle chip beside the camera count shows the page's current receive rate (for example `1.8 Mb/s`) while video plays. It shows for every signed-in user, a viewer included, and is hidden when nothing plays and in fullscreen.
- Bandwidth for admins: the combined current rate of everyone watching, the total since the web app started and the split between the home network and the internet. They are in the new admin-only **Who's online** section of the Dashboard, in `GET /api/admin/sessions` (`bandwidth`) and in `holocron user sessions [--json]`.
- How it is measured: each open page reports the rate and the bytes it received with the status check-in it already sends, so the figures are as the browsers report them. Holocron sums them in memory only (no disk write, no new connection or timer, no MediaMTX API) and ignores implausible reports, counting them. Recording traffic, viewers on another program (VLC, a phone app) and frozen browser tabs are not included, and the total is lost when the web app restarts ([docs/ui.md](docs/ui.md#how-much-video-the-viewers-receive)).

### Changed

- The "Online now" strip under the tabs is replaced by an admin-only **Who's online** section on the Dashboard; the Admin tab's table stays.

## [1.6.0] - 2026-11-05

### Added

- `holocron user sessions [--json]` and `GET /api/admin/sessions`: an admin sees who is signed in and who is watching which camera (user, role, stream, since, peer address, LAN or remote; "this PC (no login)" for the loopback listener). Memory only, no new disk write, timer or poll; the route is admin-only, read-only and also open on the default view-only HTTPS listener. The Live page names its open sessions in its existing `GET /api/live` poll (`?open=`), so a viewer who stays longer than an hour keeps showing as watching while a lost session still expires at the hour. Admins also get an "Online now" strip under the tabs (also on the view-only listener) and a "Who is online" table in the Admin tab. The loopback and HTTPS listeners now share one live-view table, so its 24-session cap counts both ([docs/ui.md](docs/ui.md#who-is-online-and-who-is-watching)).

### Changed

- CI: a push to `main` whose changed files are all `.gitignore`, `.DS_Store`, `.github/dependabot.yml` or non-Markdown files of `tests/stress` no longer starts the full run; a manual run is unchanged. No shipped behaviour changes ([docs/ci.md](docs/ci.md#when-it-does-not-run)).
- Tests: the prune sandbox guard in the `cmd/holocron`, `internal/prune` and `internal/supervise` tests now names the folder `t.TempDir` uses, so the suite passes with `GOTMPDIR` set outside `TMPDIR`; no change to the guard or to any shipped behaviour ([docs/development.md](docs/development.md)).
- Docs: live video in Firefox on a Mac is confirmed with a LAN media address (`LiveUdpAddress` `0.0.0.0:8189` plus `LiveAdvertiseHosts`); the earlier "unverified" wording is replaced.
- Docs: planning notes (`tasks/holocron/todo.md`, `plan.md`) reconciled with what has shipped. `docs/limitations.md` no longer says Holocron runs live on Windows only or that `cam discover` was never run on a real network: the Operator reports both a real-network `cam discover` check and a Raspberry Pi 4 (2 GB) install (operator-reported, not proven by CI).
- Repository: `.gitignore` now ignores macOS Finder metadata (`.DS_Store`); no change to any shipped behaviour.

## [1.5.0] - 2026-11-03

### Added

- `cameras.json` takes an optional `MAC` per camera (the camera's hardware address, `aa:bb:cc:dd:ee:ff`, validated; absent by default and a camera without it behaves exactly as before). `holocron cam add --mac` and `holocron cam set --mac` set it (`--mac ""` removes it), `cam list` and `cam show` print it, and the web Settings save keeps it.
- `holocron cam discover [--subnet CIDR ...] [--json] [--save-macs] [--apply]` finds RTSP cameras on this host's private IPv4 network (TCP 554 and each configured port, confirmed by an RTSP `OPTIONS` without a login, 800 ms per address, 64 at a time, at most a /22; public, link-local and wider subnets are refused), learns their MAC from the OS neighbour table, and compares with `cameras.json`: `known`, `new` (with a ready `holocron cam add` line), `moved` (the camera's stored MAC answers at exactly one other address; with a `holocron cam set --ip` line), `ambiguous`, `missing`, `unchecked`. `--save-macs` stores the MAC of each camera that answers at its address, `--apply` sets the new address of each `moved` camera; without them it is a dry run. `--json` has `schema` 1. Not yet run against a real camera network (tested with local fake RTSP servers).

### Fixed

- `holocron cam discover` without `--subnet` now scans the LAN the host is on instead of every private network it holds: interfaces of Docker, VMs, VPNs, tunnels and Wi-Fi direct (`docker0`, `br-*`, `veth*`, `bridge100`, `utun*`, `awdl0`, `vEthernet`, ...) and point-to-point or non-broadcast interfaces are dropped, and when the remaining LANs exceed the 1024-address limit only the one on the default route (read from the routing table) is scanned, with a note. Every automatic run and every refusal prints each interface considered with the reason it was kept or skipped, and `--json` has a new `considered` list.

## [1.4.3] - 2026-11-03

### Fixed

- A camera added, renamed, re-addressed or given another stream (Settings, `holocron cam add`/`set`, or an edit of `cameras.json`) is now served by the relay and live view at the next reconcile (`ReconcileSeconds`, 5 s by default) without `holocron restart`: before, the relay kept the cameras it was started with, so the camera's relay path was "not ready" and its live view failed. The supervisor restarts the relay only when the paths it serves or their camera address or stream changed, and the live view only when its own paths or sources did (once each, logged as `relay.restart` / `live.restart` with the reason); a reordered list, a `Record` toggle or a rename that keeps the path name restarts nothing. A relay restart interrupts every recorder that reads through the relay: by the supervisor's design each one is restarted and held until the restarted relay serves its path (at most `RelayReadyWaitSeconds`), so expect a gap of a few seconds in every camera's recording at such an edit (from the code; not yet measured against a real MediaMTX).

### Changed

- A changed camera login now says when it takes effect: `holocron secret set camera.user|camera.password`, `secret delete` of either and `secret import` print, while Holocron is running, that a restart is needed (its relay, live view and any camera recorded directly keep the login they started with) and the command, `holocron restart --detach` (or Ctrl+C and `holocron up` again when it runs in a terminal); with nothing running they say it applies at the next start. The Admin tab's Camera login note says the same, as a status live region.

## [1.4.2] - 2026-11-03

### Added

- `holocron config set` takes several `<key> <value>` pairs in one command (`holocron config set LiveUdpAddress 0.0.0.0:8189 LiveAdvertiseHosts '["192.168.1.50"]'`): they are applied to one copy, validated once as a whole and written atomically only if all of it is valid, so keys that are valid only together (LAN live view) can be set without hand-editing `holocron.config.json`. A refused command writes nothing; a key given twice is refused. A single-key refusal by a rule across keys now ends with the combined form.
- `holocron doctor` checks the camera list (`setup.cameras`): it reads `cameras.json` as the supervisor does and fails when the file does not exist (fix: `holocron cam add --name N --ip HOST --record`) or is invalid (the message `holocron config validate` prints), warns when the list is empty, and says how many cameras it holds otherwise. Before, doctor said `ok configuration` for a setup that `holocron up` then refused (exit 21).

### Changed

- `holocron doctor` right after a start says `STARTING` instead of `BROKEN`: while the supervisor is younger than its start-up grace (90 s with the default relay waits, longer when they are raised), the problems only a start explains (a camera not reported yet, a relay or live path not ready, a listener not up, no new footage yet, no pruner run yet) are warnings reading `starting up (N s old): re-run in a minute`, with `startingUp: true` in `--json`, and the verdict is `STARTING` (exit 0, as `DEGRADED`). Any other failure still makes it `BROKEN` (exit 1), and after the grace the same problems fail as before.

## [1.4.1] - 2026-11-02

### Fixed

- macOS: process inspection is implemented (sysctl `kern.proc.pid`, `kern.procargs2`, `kern.proc.all`; it returned "not implemented" before). With it the host writes `host.json`, the web and relay roles are listed for `holocron down`, `down` can stop a detached host, and `holocron doctor` no longer reports a running host as missing or its own web port as held by another program. Cross-compiled for darwin/amd64 and darwin/arm64 and unit-tested on Linux; not yet run on a Mac.
- Live view: a camera that records its sub stream (`Stream` equal to `LiveSubStream`, default `stream2`) showed "No picture from this camera", because the page always asked for the sub stream and such a camera only offers main. A tile now plays sub when the camera offers it and main otherwise, re-checked at every poll of the camera list, and the enlarged view of a one-stream camera shows no HD chip or Retry HD and opens no second session for the same picture. The diagnostics line names the stream the attempt asked for.

## [1.4.0] - 2026-11-02

### Added

- A macOS Intel release archive, `holocron_<version>_darwin_amd64.tar.gz` (with its SBOM and checksum). Until now only Apple silicon was published, and the arm64 binary fails on an Intel Mac with `bad CPU type in executable`. The README says how to tell which Mac you have (`uname -m`) and how to clear the Gatekeeper quarantine flag. The Intel build is cross-compiled in CI and has not been run on an Intel Mac by the author.

## [1.3.2] - 2026-10-29

### Changed

- The iPhone certificate steps (Phone tab, Admin tab, `holocron tls ca`) say they have not been tested with Holocron; the README, `docs/ui.md` and `docs/limitations.md` list the clients that were tested (a Windows PC and an Android phone, including live video over the internet) and state that iPhone and iPad are not.

### Fixed

- Web app: a down camera's "No footage since ..." line in the camera table, and the line under a camera's name in the phone's compact rows, were cut off with an ellipsis; they now show in full and wrap on narrow screens. Admin > System no longer shows a blank gap between the Reload configuration heading and its description, and the pages use a plain hyphen where they showed an em dash (the empty table cells and the Footage note).

## [1.3.1] - 2026-10-29

### Fixed

- Web app: signing in from a phone failed with "Invalid username or password" when the keyboard appended a space after the suggested user name; white space around a user name sent by the sign-in, setup or Admin form is now ignored (in the lookup, the per-name lockout and `auth.log`), the password is still taken exactly as typed ([docs/ui.md](docs/ui.md#first-run-the-setup-page-and-signing-in)).

## [1.3.0] - 2026-10-29

### Added

- Remote access, off by default: `web.remoteHost` lets the HTTPS login listener answer to one public DNS name; requests from public peer addresses are viewer-only, with a stricter sign-in limit, shorter sessions, HSTS, a `web.remote` doctor check and a `holocron status` line ([docs/ui.md](docs/ui.md#reaching-holocron-from-outside-the-home-network)).
- A trusted certificate for the remote name: with `web.remoteHost` set, a second local CA constrained to exactly that name serves its own server certificate by SNI (the LAN certificate is unchanged), installable only from the home network via the Phone tab or `holocron tls ca --remote`, checked by `holocron doctor`; remote sessions show "viewing only" ([docs/ui.md](docs/ui.md#reaching-holocron-from-outside-the-home-network)).
- Live video from outside the home network, off by default: `LiveAdvertiseRemoteHost` offers the `web.remoteHost` name to browsers for video (resolved at each session, so a new public IP needs no restart) once the router forwards the media UDP port; a `live.remote` doctor check (`--deep` resolves the name), and live tiles that say why a session from outside gets no video ([docs/ui.md](docs/ui.md#live-video-from-outside-the-home-network)).
- Terminal: `holocron status` and `holocron doctor` name the running version on their first line (`holocron v1.1.2 status - root E:\cameras`, `holocron v1.1.2 (windows/amd64)`), and `holocron doctor --json` has a top-level `version`; `holocron help` already did.
- Web app: every tab's footer shows `Holocron <version>` to signed-in users and on the loopback page (never on the sign-in or setup page), Admin > System has an "About this Holocron" block (version, platform, Go version, recording since), and a page left open across an upgrade says "Holocron was updated to <new>. Reload this page (Ctrl+F5) to use it." with a Reload button; `GET /api/status` gains an additive `app` object.

## [1.1.2] - 2026-10-29

### Changed

- Web app: a camera's last error on the Dashboard is put into words, with the time and whether it is handled ("At 12:03 the camera stream ended after 4 h 40 min. Restarted automatically; recording resumed." instead of "ffmpeg exited with code 0 after 16827s"), as a calm note while the camera records and an error while it does not; the original text stays in the tooltip and under Details, and a note older than 24 h moves under Details.
- Web app: a camera that restarted once or twice in the last hour keeps its green "Recording" chip (the camera note tells what happened); the amber chip is now "Unstable" and appears at 3 restarts in the hour, the level where `holocron doctor` warns. A camera switched off on purpose no longer shows a red "Not recording now." note.

## [1.1.1] - 2026-10-29

### Fixed

- `holocron doctor`: the `recording.segment` check no longer warns at every sunrise and sunset, when a camera switches between its infrared night and colour day profiles and its bitrate changes 3 to 4 times; it now judges the newest closed segment against the camera's closed segments of the last 24 h (a warning below half the lowest rate, a stalled or black stream, or above 1.5 times the peak rate, a runaway) instead of the median of 2 h, which is still shown; an empty closed segment warns ("no data") and is never part of the baseline. The JSON data adds `peakRatio`, `lowestRatio` and `peakCompared`.

## [1.1.0] - 2026-10-29

### Changed

- Web app: the Dashboard leads with a status summary ("Recording 6 of 6 cameras. Nothing needs attention." or what needs attention, with links to the camera or to Admin > Health) and no longer has a Start or Stop control; while Holocron is not running a notice gives `holocron up --detach`, and an admin gets one Start Holocron button.
- Web app: switching a camera's recording off no longer asks; a toast offers Undo for 8 s instead.
- Web app: Stop Holocron moved to Admin > System, in a Danger zone, behind a dialog that says what stops and how to start it again and needs STOP typed; after a stop the page says "Holocron has stopped" instead of "Server unreachable".
- Web app: on a phone the tab bar scrolls instead of clipping the Admin tab, buttons and switches are at least 44 px tall, and busy and primary buttons meet AA contrast.
- Web app: the page, sign-in and first-user pages are named Holocron (they said "IPCCTV control"), and the Stop advice names the logon task, the systemd unit and the launchd agent.
- Web app: the Start and Stop buttons for the recorder and the viewers, which could never work (the viewers no longer exist and the recorder cannot be stopped apart from the rest), were removed together with the control row.

### Added

- Web app: Admin > System > Reload configuration (`POST /api/admin/reload`, admin only, audited as `web.admin.reload`).

### Fixed

- Web app: Start pressed within 5 s of a Stop was refused with "the supervisor is already running"; a start or a stop now makes the next request check the supervisor again.

## [1.0.1] - 2026-10-28

The first release built and published by the release pipeline. The program is the same as 1.0.0: the tag `v1.0.0` was made before the pipeline existed and has no downloadable files, so this version is the first one with archives, checksums, SBOMs and build attestations. Everything new is in the release process.

### Added

- A release process: pushing a `vX.Y.Z` tag of a `main` commit builds the release with GoReleaser (`.goreleaser.yaml`, `.github/workflows/release.yml`) and publishes a GitHub Release with archives for windows/amd64, linux/amd64, linux/arm64 and darwin/arm64, `checksums.txt` (SHA-256), an SPDX SBOM per archive and a build provenance attestation; the notes are this file's section for the version. Builds use `-trimpath` and the commit time, so the same commit builds the same bytes.
- CI job `release-check`, which runs `goreleaser check` and a snapshot release on every push to `main`.
- Dependabot version updates for the pinned GitHub Actions (`.github/dependabot.yml`).
- A repository ruleset to import once, `.github/rulesets/protect-release-tags.json`, that stops a `v*` tag from being moved or deleted.
- This changelog and the release runbook, [docs/releasing.md](docs/releasing.md).

## [1.0.0] - 2026-10-28

The first version of Holocron in its own repository: a Go network video recorder in one executable, `holocron` (`holocron.exe` on Windows), live on Windows since 22 Oct 2026. Earlier history is in the original repository `windows-terminal-IPCCTV-dashboard` (branch `portable-nvr`).

### Added

- Recording with audio: each camera recorded by `ffmpeg` as a stream copy into fixed-length segments (15 minutes by default), with no re-encoding.
- Self-healing: a supervisor restarts a recorder that exits or stalls, with backoff, and cameras are read through a relay (MediaMTX) so the recorder and the live view share one camera session.
- A web app: Dashboard, Live (WebRTC), Footage, Settings and an Admin tab, with sign-in and the roles admin and viewer; an optional HTTPS listener with its own local certificate authority for phones and the LAN.
- Retention by free space: the pruner deletes the oldest footage to keep the `ReserveGB` watermark.
- The archive layout of decision D20: new segments land in each camera's folder (the spool) and closed ones are filed into `<Camera>/YYYY-MM-DD/`; `holocron archive migrate` and `holocron archive flatten` move an archive between the flat and the day-folder layout.
- Alerts through the desktop, the Windows event log, the log file, a push channel and a webhook, and `holocron alert test`.
- `holocron doctor`, a read-only health check with a fix for every problem it finds.
- Builds for Windows (first-class and live), Linux and macOS, cross-compiled and tested in CI.
- Licence: [PolyForm Noncommercial License 1.0.0](LICENSE) (decision D22).

[Unreleased]: https://github.com/karadimnik/holocron/compare/v1.8.0...HEAD
[1.8.0]: https://github.com/karadimnik/holocron/compare/v1.7.0...v1.8.0
[1.7.0]: https://github.com/karadimnik/holocron/compare/v1.6.0...v1.7.0
[1.6.0]: https://github.com/karadimnik/holocron/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/karadimnik/holocron/compare/v1.4.3...v1.5.0
[1.4.3]: https://github.com/karadimnik/holocron/compare/v1.4.2...v1.4.3
[1.4.2]: https://github.com/karadimnik/holocron/compare/v1.4.1...v1.4.2
[1.4.1]: https://github.com/karadimnik/holocron/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/karadimnik/holocron/compare/v1.3.2...v1.4.0
[1.3.2]: https://github.com/karadimnik/holocron/compare/v1.3.1...v1.3.2
[1.3.1]: https://github.com/karadimnik/holocron/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/karadimnik/holocron/compare/v1.1.2...v1.3.0
[1.1.2]: https://github.com/karadimnik/holocron/compare/v1.1.1...v1.1.2
[1.1.1]: https://github.com/karadimnik/holocron/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/karadimnik/holocron/compare/v1.0.1...v1.1.0
[1.0.1]: https://github.com/karadimnik/holocron/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/karadimnik/holocron/releases/tag/v1.0.0
