# discover

Finds RTSP cameras on this host's private networks and compares what answers with `cameras.json`. The one scanner behind
`holocron cam discover` and the web app's Settings screen; what it sends, the bounds and the states:
[configuration.md](../../docs/configuration.md#find-cameras-on-the-network).

- `Run(ctx, deps, subnets, camerasPath, started)` picks the networks (`lan.Select`, or `lan.ParseSubnet` per `--subnet`), probes
  them (`ProbeRTSP`, also `cam test`'s and doctor's probe), reads MACs from the neighbour table and returns a `Report`. It
  writes nothing. `*Error` says why nothing was scanned.
- `Compare` and `Changes` are pure: camera states, device states and the edits that follow.
- `Apply` writes the allowed changes through `app.SetCamera`; `StillApplies` guards a change taken from an earlier report.
- `Deps` are the seams (dial, neighbour table, interfaces, routes, timeout, probes in flight); `System()` is the real network.

Tests: `discover_test.go` (the comparison matrix), `cmd/holocron/discover_test.go` (the scan over local fake RTSP servers).
