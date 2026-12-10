# Holocron cheat sheet

One page of lookups. First time here: [holocron-quickstart.md](holocron-quickstart.md). Every command accepts `--help` (`holocron up --help`, or `holocron help up`); global flags go before the command: `--config FILE`, `--root DIR`, `-v`/`-vv` (more detail for this run), `--json` (where a command has it).

## I want to...

| I want to... | Command |
| --- | --- |
| do the daily check (30 seconds) | `holocron status`, then `holocron archive stats`, then `holocron logs --level warn --since 24h` |
| start / stop / restart everything | `holocron up --detach` / `holocron down` / `holocron restart --detach` |
| start in this window (closing it stops everything) | `holocron up` |
| see status as JSON | `holocron status --json` |
| check everything when in doubt (recording, live view, connections, web, disk, processes) | `holocron doctor` ([health check](#health-check)) |
| the same check without a terminal | the web app's Admin tab, **Health** section (admin only; the same document as `holocron doctor --json`, fixes with a Copy button) |
| only the problems / one group / for a script | `holocron doctor --quiet` / `holocron doctor --group recording` / `holocron doctor --json` |
| add a camera (records at once with `--record`) | `holocron cam add --name Garage --ip 192.168.1.50:8554 --record` |
| remove a camera (recordings stay; its own login is deleted) | `holocron cam remove Garage` |
| record / stop recording one camera | `holocron cam enable Garage` / `holocron cam disable Garage` |
| record / stop recording all cameras | `holocron cam enable all` / `holocron cam disable all` |
| change a camera's address or stream | `holocron cam set Garage --ip 192.168.1.50 --quality stream2` |
| list cameras / test one (TCP and RTSP OPTIONS, no login) | `holocron cam list` / `holocron cam test Garage` |
| find the cameras on this network (no login; prints a `cam add` line per new one, changes nothing) | `holocron cam discover` / `holocron cam discover --subnet 192.168.1.0/24` |
| store each answering camera's MAC / follow cameras whose DHCP address changed | `holocron cam discover --save-macs` / `holocron cam discover --apply` |
| the same in the web app (admins): scan, add a new camera, fix a moved one | Settings > Find cameras on the network > **Discover** |
| read a config value / change / put back the default | `holocron config get ReserveGB` / `holocron config set ReserveGB 30` / `holocron config unset ReserveGB` |
| check both config files / see every effective value | `holocron config validate` / `holocron config show` |
| switch live view on or off (applied at once) | `holocron live enable` / `holocron live disable` |
| read warnings of the last day | `holocron logs --level warn --since 24h` |
| read one component or one action | `holocron logs --component web --since 1h`, `holocron logs --action camera.add` |
| follow the log | `holocron logs -f` |
| change a log level now (needs the supervisor running) | `holocron log level supervisor debug` (all components: `holocron log level all info`; keep it: add `--save`) |
| archive size, GB per day, days left | `holocron archive stats` |
| know how many days are kept | retention is the free-space watermark (`ReserveGB`), not a day count: about 3.7 days at 78 GB/day on the 466 GB disk (measured 2026-10-27 on the Operator's machine; documented-only, record `tasks/holocron/layout-redesign-research.md`). It moves with bitrate, camera count and `ReserveGB`, not with the day-folder layout; read the live projection from `holocron archive stats` |
| file the flat history into day folders now (the plan, then apply it; safe while recording; the mover does it by itself within minutes of a start, so this is optional) | `holocron archive migrate`, then `holocron archive migrate --now` |
| put the archive back flat (required before the old PowerShell system runs again: it reads only the camera folder itself; Holocron stopped first with `holocron down`) | `holocron archive flatten`, then `holocron archive flatten --now` |
| preview what the pruner would delete | `holocron prune --dry-run` (deleting: `holocron prune --now --yes`, only with no supervisor running) |
| compare two archives (read only) | `holocron archive compare --old E:\cameras --new D:\holocron-shadow` |
| add / change password / list users | `holocron user add anna`, `holocron user passwd anna`, `holocron user list` (password on standard input) |
| make a view-only user / change a role | `holocron user add bob --role viewer`, `holocron user role bob admin` |
| remove a user / lift a lockout | `holocron user remove bob`, `holocron user unlock bob` |
| who is signed in / watching now, and how much video they receive (home, tailnet, internet) | `holocron user sessions` (needs the web app running) |
| end one unwanted session (not all of a user's) | the **End** button in Admin > Who is online, or `holocron user sessions --end <id>` (ids are in `holocron user sessions`) |
| tell Holocron the reverse proxy (tailscale serve + nginx) so tailnet visitors are told apart from the LAN | `holocron config set web.trustedProxy 127.0.0.2`, then `holocron restart --detach` ([how-to](ui.md#how-to-tailscale-serve-in-front-of-nginx-in-front-of-holocron)) |
| show the CA to install on a phone / export it | `holocron tls ca` / `holocron tls print --out ca.crt` |
| show the remote CA (web.remoteHost) to install on a phone, at home only | `holocron tls ca --remote` |
| store the shared camera login (a running system needs `holocron restart --detach` to use a new one; the command says so) | `holocron secret set camera.user`, `holocron secret set camera.password` |
| give one camera its own login (user name, then password, on standard input) / back to the shared one | `holocron cam set Garage --login` / `holocron cam set Garage --shared-login` |
| take the login from the old PowerShell system's `camera_creds.xml` (Windows only; the file is left untouched) | `holocron secret import --from C:\old\camera_creds.xml` |
| list stored secret names (never values) | `holocron secret list` |
| start at logon: install / status / off / on / remove | `holocron install`, `holocron autostart status`, `holocron autostart disable`, `holocron autostart enable`, `holocron uninstall` |
| see what install would do | `holocron install --dry-run` |
| open the web app / print its address | `holocron open` / `holocron open --print` |
| test the alert channels | `holocron alert test` |
| see the version | `holocron version`; `holocron status`, `holocron doctor` and `holocron help` also name it on their first line, the web app in its page footer |

Names with a space need quotes: `holocron cam enable "Front Door"`. `--since` takes `10m`, `24h` or a time like `2026-10-22T09:00:00+03:00`, not `1d`.

## Health check

`holocron doctor` is read-only: it starts, stops and restarts nothing, opens no camera session beyond RTSP OPTIONS and writes only a small probe file in each of four folders (root, state, logs, configuration) that it removes again. The first line names the build: `holocron <version> (<os>/<arch>)`, for example v1.1.2 on windows/amd64. Every other line is `ok`, `info`, `warn` or `fail`; every `warn` and `fail` has a `fix:` line under it with the command or the edit. The last line is `HEALTHY`, `DEGRADED (n warning(s))`, `STARTING (n warning(s))`, `BROKEN (n failure(s))` or `NOT RUNNING` (then each runtime group says `not checked: nothing is running`). Exit 1 when any line is `fail`, else 0. `STARTING` (exit 0) means the supervisor started less than about 90 s ago and some problems are only the start still under way (a camera not reported yet, relay or live not ready, no new footage yet, the pruner not run yet): those lines are `warn` and read `starting up (N s old): re-run in a minute`. Run doctor again a minute later; after the grace the same problems are `fail` again, and a problem a start does not explain (a camera that does not answer, a missing camera login) is `fail` and `BROKEN` even during the grace.

| Group | Checks |
| --- | --- |
| `setup` | configuration, the camera list (`cameras.json` missing or invalid: fail, as `holocron up` would stop; empty: warn), ffmpeg (a development build is `info`, release unknown, assumed 5.0 or later), MediaMTX, ports, folders, archive root, clock, camera login, status, autostart, the old PowerShell system's scheduled tasks (Windows, read only) (`--setup-only` prints only this group) |
| `recording` | heartbeat age, each camera alive, input `relay` (`direct` warns), restarts in the last hour (warn 3, fail 10), the newest segment GROWS on disk (sampled every 2 s, up to 10 s, until it does), gaps above 2 s in the last 24 h, the newest closed segment's rate against the last 24 h (warns below half the lowest rate or above 1.5 times the peak, so the day and night profiles of a camera are both normal; the median of 2 h is shown; `--deep`: ffprobe it for video and `pcm_alaw` audio) |
| `connections` | each camera answers TCP and RTSP OPTIONS (as `cam test`), the relay serves every camera's path (with its readers), the expected listeners answer |
| `live` | the live instance alive, the web role's live-secret login accepted by it (the 22 Oct 502), every camera's live paths |
| `web` | the web role alive, `GET /api/status` on loopback (control path), HTTPS handshake, certificate days left, the CA's fingerprint, a login user, web errors of the last hour |
| `storage` | free space against the reserve (at the reserve edge is normal), the pruner's last run (blocked fails, circuit breaker warns), the ownership marker, segments per camera in 24 h (a misfiled segment warns), files the pruner cannot see (`storage.unseen`: a misfiled segment, anything else in a day folder, a segment in a folder it does not enter: warns), spool backlog (`storage.backlog`: warns when a camera folder holds more than 4 segments 15 minutes after the supervisor started, so the mover is stuck) |
| `system` | stray or orphan processes, a supervisor that no Holocron host started (for example the old PowerShell system's), two supervisors, autostart runs this executable with this config, log errors of 24 h, alert channels, version, `HOLOCRON_SANDBOX_ONLY` / camera login variables in this window |

`--json` prints one document: `schema` 1, `version`, `root`, `groups`, `checks` (`id`, `group`, `level`, `title`, `detail`, `fix`, `data`) and `summary` (`verdict`, `running`, counts, `elapsedMs`).

## Files and folders

Windows paths are shown. On Linux and macOS the configuration folder is as in the first row and the `auth` and `tls` folders sit under a `holocron` folder of the OS's state or configuration base (`internal/osx/env.go`).

| What | Where | Written by |
| --- | --- | --- |
| program and configuration | `holocron.exe`, `holocron.config.json`, `cameras.json` in one folder (Linux: `~/.config/holocron`; macOS: `~/Library/Application Support/holocron`); `--config FILE` overrides | you; `cam` and `config set` edit them atomically |
| status (single writer) | `<root>\_state\status.json` | the supervisor, every 5 s |
| control API address and key | `<root>\_state\ctl.addr`, `ctl.secret` (owner only) | the supervisor while it runs |
| one-supervisor lock, stop request | `<root>\_state\supervisor.lock`, `stop.request` | the supervisor; `down` |
| process records for `down` | `<root>\_state\host.json`, `children.json`, `webchild.json` | host, supervisor, host |
| ownership marker (pruner deletes only here) | `<root>\_state\archive-owner.json` | the supervisor claims the root |
| autostart record | `<config folder>\_state\install.json` | `holocron install` |
| logs | `<root>\_logs\holocron.log` (+ `.1`), `audit.log` | every role and command |
| recordings, the spool (the open segment and the newest closed one) | `<root>\<Camera_Name>\<Camera_Name>_YYYYMMDD_HHMMSS+hhmm.mkv` (`+hhmm` is the local UTC offset, for example `+0300`) | ffmpeg, 15-minute segments (default `SegmentSeconds` 900) |
| recordings, filed days (the local date in the file name; never write here by hand) | `<root>\<Camera_Name>\YYYY-MM-DD\<Camera_Name>_YYYYMMDD_HHMMSS+hhmm.mkv` | the mover (`MoveToDayFolders`), `archive migrate`; undone by `archive flatten` |
| web users, sessions, relay and live secrets | `%LOCALAPPDATA%\IPCCTV\camui\auth` (`users.json`, `sessions.json`, `signins.json`, `relay_api_secret.txt`, `live_view_secret.txt`) | web role, supervisor; never open or copy them |
| local CA and server certificate | `%LOCALAPPDATA%\IPCCTV\tls` (`ca.crt`, `ca.key`, `leaf.crt`, `leaf.key`; with web.remoteHost also `ca-remote.crt`, `ca-remote.key`, `leaf-remote.crt`, `leaf-remote.key`) | `tls ca`, `tls ca --remote`, first HTTPS start |
| camera logins | Windows Credential Manager (`holocron/camera.user`, `holocron/camera.password`; a camera's own: `holocron/camera.<key>.user`, `.password`); file backend: `secrets.enc` + `secrets.key` in the auth folder | `secret set`, `secret import` |
| relay and live MediaMTX config | `RestreamerConfigPath`, `LiveConfigPath` (default `C:\mediamtx\mediamtx.yml`, `mediamtx-live.yml`) | the supervisor generates them |

## Ports

| Port | What | Key |
| --- | --- | --- |
| 8787 TCP | web app, loopback only, no sign-in | `web.listen` |
| 8443 TCP | web app over HTTPS on the LAN, sign-in; off until set | `web.tlsListen` (for example `192.168.1.50:8443`); the only TCP port a router may forward, for `web.remoteHost` ([remote access](ui.md#reaching-holocron-from-outside-the-home-network)) - never 8787 |
| 8554 TCP | relay RTSP (cameras served once, recorders read it) | `RelayBase` |
| 9997 TCP | relay control API, loopback | `RelayApiBase` |
| 8889 TCP | live view WHEP, loopback | `LiveWhepAddress` |
| 8189 UDP | live view media | `LiveUdpAddress`; forwarded by the router (external port = this port) only for [live video from outside](ui.md#live-video-from-outside-the-home-network) (`LiveAdvertiseRemoteHost`) |

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | ok (`status`: running) |
| 1 | refused, blocked or failed: `NOT RECORDING`, survivors after `down`, a `doctor` fail, a refused `config set`, `status`: not running (no status file, stale heartbeat, stopped), `prune` refused, `archive compare` found differences, `archive migrate` or `archive flatten` refused or left a conflict or an error |
| 2 | usage: unknown command, bad flag, missing input, sandbox guard |
| 20 | another supervisor holds the archive (not restarted): another Holocron, or the old PowerShell system (see the `system` group of `holocron doctor`) |
| 21 | configuration fault: no camera login, ffmpeg older than 5.0 (alert 102) |

## Alerts

| Id | Level | Action |
| --- | --- | --- |
| 100 | Error | supervisor stopped unexpectedly, being restarted: note it; a second one in a day is a rollback trigger |
| 101 | Warning | recording again: nothing |
| 102 | Error | restart budget spent (5 in 30 min) or configuration fault, it STAYS DOWN: `holocron logs --level warn --since 1h`, fix, `holocron up --detach`, or roll back |
| 103 | Warning | the console window was closed: `holocron up --detach` |
| 104 | Error | the web app crashed 5 times in 30 minutes, recording unaffected: `holocron logs --component web` |
| 110 | Warning | a camera has made no file progress for about 15.6 minutes: `holocron cam test "<name>"` |
| 120 | Error | pruning disabled, the root is unsafe: `holocron doctor`, `holocron prune --dry-run` |
| 121 | Error | free space below the reserve and nothing deletable: free disk, or lower `ReserveGB` |
| 122 | Error | the age rule's circuit breaker held a deletion: check `MaxRetentionDays` |
| 130 | Error | the relay refused Holocron's login: `holocron restart --detach` |

## The ten likeliest problems

Whatever the symptom, `holocron doctor --quiet` first: it prints each problem with its fix.

| Symptom | Fix |
| --- | --- |
| Live tiles stay "Connecting" / 502 | the supervisor and the web role read different live secrets. Current builds resolve the path with one function for both (`LiveSecretPath`, `internal/config/KEYS.md`); `holocron doctor --group live` checks that the login is accepted. On a mismatch set `LiveSecretPath` to one file and `holocron restart --detach` |
| `already running: supervisor pid ...` or exit 20 and you think nothing runs | another program holds the root: another Holocron (`holocron --config <its-config> down`) or the old PowerShell system (see the `system` group of `holocron doctor`): stop it by its own means, then `holocron up --detach` |
| `web app: not answering on 127.0.0.1:8787`, `doctor` warns port 8787 held | another program holds the port (possibly the old system's web UI): find it with `netstat -ano \| findstr :8787` and stop it by its pid, or move `web.listen`. `curl` from WSL may not reach a Windows loopback listener (WSL2 behaviour, UNVERIFIED here): use a Windows browser |
| `refused by the sandbox guard`, exit 2 | `HOLOCRON_SANDBOX_ONLY` is set in this window: `Remove-Item Env:HOLOCRON_SANDBOX_ONLY` |
| Defender blocks `holocron.exe` | change nothing in Defender; read Protection history, then [autostart.md](autostart.md#known-issue-microsoft-defender) and the recorded steps in [the cutover record](../tasks/holocron/cutover-runbook.md#p3-the-program-in-a-permanent-folder) |
| a camera is `DOWN` / alert 110 | `holocron cam test "<name>"`; check power and network; the supervisor keeps retrying; cameras serve only two RTSP sessions |
| disk below the reserve / alert 121 | `holocron archive stats`, `holocron prune --dry-run` for the reason; free space; lowering `ReserveGB` (`holocron config set`, then `holocron restart --detach`) is a decision, not a fix |
| `NOT RECORDING`, exit 21 | no camera login (`holocron secret set camera.user` and `camera.password`, or `secret import`), or ffmpeg older than 5.0. `HOLOCRON_CAMERA_USER` / `HOLOCRON_CAMERA_PASSWORD` in the environment win over the stored login: `dir Env:HOLOCRON*` |
| nothing records after you closed the window | alert 103: the visible-window logon task is the system: `holocron up --detach`, or `holocron install --window hidden` |
| `install` refuses | "transient": run `holocron.exe` from a permanent folder; "old tasks are enabled": disable `IPCCTV-*` first, never both systems |

## Rollback in four lines

Full procedure and the rehearsal: [rollback.md](rollback.md).

1. `holocron down` (expect `stopped: 0 survivors`), then `holocron archive flatten --now` (dry run first; the old system reads only the files directly in a camera folder, so filed days must come back), then `holocron autostart disable`.
2. Start the old system as the original repository's own documentation says (`windows-terminal-IPCCTV-dashboard`, branch `master`); [rollback.md](rollback.md) has the steps for this machine.
3. Check the old system with its own status tools; `holocron status` should say not running.
4. Leave the Holocron files where they are (the footage is flat again after step 1); both systems never record at once, and do not start Holocron again before step 2 (its mover would file the segments again).
