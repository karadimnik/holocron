// Package discover finds RTSP cameras on this host's private networks and compares what answers with
// the camera list. It is the one scanner behind `holocron cam discover` and the web app's Settings
// screen. No camera login is read or sent.
package discover

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"holocron/internal/app"
	"holocron/internal/config"
	"holocron/internal/lan"
)

// Dialer opens a connection (net.Dialer.DialContext).
type Dialer = func(ctx context.Context, network, addr string) (net.Conn, error)

// Deps are the scan's seams: the network, the neighbour table, the interfaces.
type Deps struct {
	Dial          Dialer
	Table         lan.Table
	Interfaces    func() ([]lan.IfaceAddr, error)
	Routes        lan.Routes
	Timeout       time.Duration // per address and port
	InFlight      int           // probes at once
	AllowLoopback bool          // tests only: a subnet may be in 127.0.0.0/8
}

// System is the real network with the product's bounds.
func System() Deps {
	return Deps{Dial: (&net.Dialer{}).DialContext, Table: lan.System(), Interfaces: lan.InterfaceAddrs, Routes: lan.SystemRoutes(), Timeout: 800 * time.Millisecond, InFlight: 64}
}

// Error is why a run did not scan. Usage marks a refused subnet; Refused marks an automatic run that
// could not choose among the networks, listed in Considered.
type Error struct {
	Msg        string
	Usage      bool
	Refused    bool
	Considered []lan.Considered
}

func (e *Error) Error() string { return e.Msg }

// Run scans subnets (none: the LAN(s) this host is on) and compares what answers with the camera
// list at camerasPath. It writes nothing; started (may be nil) is called just before the probes go out.
func Run(ctx context.Context, d Deps, subnets []string, camerasPath string, started func(*Report)) (*Report, error) {
	rep := &Report{Schema: 1, DryRun: true, Considered: []lan.Considered{}, Notes: []string{}, Cameras: []Camera{}, Devices: []Device{}, Changes: []Change{}}
	nets, self, err := selectSubnets(ctx, d, subnets, rep)
	if err != nil {
		return nil, err
	}
	hosts, err := lan.Hosts(nets, self)
	if err != nil {
		return nil, &Error{Msg: err.Error(), Usage: true}
	}
	cams, err := app.LoadCameras(camerasPath)
	if err != nil {
		return nil, err
	}
	rep.Ports = ports(cams.List)
	rep.Addresses = len(hosts)
	if started != nil {
		started(rep)
	}
	start := time.Now()
	devs := scan(ctx, d, hosts, rep.Ports)
	rep.DurationMs = time.Since(start).Milliseconds()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if table, err := d.Table.Read(ctx); err != nil {
		rep.NeighbourError = err.Error()
	} else {
		macs := map[netip.Addr]string{}
		for _, n := range table {
			macs[n.IP] = n.MAC
		}
		for i := range devs {
			devs[i].MAC = macs[devs[i].IP]
		}
	}
	inScan := func(a netip.Addr) bool {
		for _, n := range nets {
			if n.Contains(a) {
				return true
			}
		}
		return false
	}
	rep.Cameras, rep.Devices = Compare(cams.List, devs, inScan)
	rep.Changes = Changes(cams.List, rep.Cameras, devs)
	return rep, nil
}

// selectSubnets is the subnets given, or the LAN(s) this host is on (lan.Select); self is this
// host's own addresses (never probed).
func selectSubnets(ctx context.Context, d Deps, values []string, rep *Report) ([]netip.Prefix, map[netip.Addr]bool, error) {
	self := map[netip.Addr]bool{}
	addrs, ierr := d.Interfaces()
	for _, a := range addrs {
		if a.Flags&net.FlagLoopback == 0 {
			self[a.Addr.Addr()] = true
		}
	}
	var nets []netip.Prefix
	if len(values) > 0 {
		for _, v := range values {
			p, err := lan.ParseSubnet(v, d.AllowLoopback)
			if err != nil {
				return nil, nil, &Error{Msg: "--subnet " + err.Error(), Usage: true}
			}
			nets = append(nets, p)
		}
	} else {
		if ierr != nil {
			return nil, nil, &Error{Msg: fmt.Sprintf("this host's network interfaces cannot be read (%v)", ierr)}
		}
		routes, rerr := d.Routes.Default(ctx)
		sel := lan.Select(addrs, routes, rerr)
		rep.Considered = append(rep.Considered, sel.Considered...)
		rep.Notes = append(rep.Notes, sel.Notes...)
		if sel.Refusal != "" {
			return nil, nil, &Error{Msg: sel.Refusal, Refused: true, Considered: sel.Considered}
		}
		for _, l := range sel.Nets {
			nets = append(nets, l.Net)
		}
	}
	for _, n := range nets {
		rep.Subnets = append(rep.Subnets, n.String())
	}
	return nets, self, nil
}

// ConsiderationLines is one line per network considered: kept or skipped, interface, network, why.
func ConsiderationLines(cs []lan.Considered) string {
	width := 0
	for _, c := range cs {
		width = max(width, len(c.Name))
	}
	var b strings.Builder
	for _, c := range cs {
		verdict := "skipped"
		if c.Kept {
			verdict = "kept"
		}
		fmt.Fprintf(&b, "  %-7s %-*s %-18s %s\n", verdict, width, c.Name, c.CIDR, c.Reason)
	}
	return b.String()
}

// Report is one run; --json prints it as is (docs/configuration.md#find-cameras-on-the-network).
type Report struct {
	Schema         int              `json:"schema"`
	Subnets        []string         `json:"subnets"`
	Considered     []lan.Considered `json:"considered"`
	Ports          []int            `json:"ports"`
	Addresses      int              `json:"addresses"`
	DurationMs     int64            `json:"durationMs"`
	NeighbourError string           `json:"neighbourError,omitempty"`
	Notes          []string         `json:"notes"`
	Cameras        []Camera         `json:"cameras"`
	Devices        []Device         `json:"devices"`
	Changes        []Change         `json:"changes"`
	DryRun         bool             `json:"dryRun"`
	Reload         string           `json:"reload,omitempty"`
}

// Camera is a camera of cameras.json: known (answers at its address), moved (does not; one
// device with its MAC answers elsewhere), ambiguous (several do, or the one is another camera's
// address), missing, or unchecked (a hostname, or outside the scanned subnets).
type Camera struct {
	Name       string   `json:"name"`
	Address    string   `json:"address"`
	MAC        string   `json:"mac,omitempty"`
	State      string   `json:"state"`
	Found      string   `json:"found,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
	Note       string   `json:"note,omitempty"`
	Command    string   `json:"command,omitempty"`
}

// Device is an address that answered: known, moved or ambiguous (a camera's, see
// Camera), new (RTSP, in no camera), or open (the port accepts TCP but does not speak RTSP).
type Device struct {
	IP      string `json:"ip"`
	Port    int    `json:"port"`
	MAC     string `json:"mac,omitempty"`
	State   string `json:"state"`
	Camera  string `json:"camera,omitempty"`
	Answer  string `json:"answer,omitempty"`
	Note    string `json:"note,omitempty"`
	Command string `json:"command,omitempty"`
	// Suggested is the name offered for a new device ("Camera <last octet>").
	Suggested string `json:"suggested,omitempty"`
}

// Change is one edit --apply (IP) or --save-macs (MAC) makes, or would make in a dry run.
type Change struct {
	Camera  string `json:"camera"`
	Field   string `json:"field"`
	From    string `json:"from"`
	To      string `json:"to"`
	Applied bool   `json:"applied"`
	Error   string `json:"error,omitempty"`
}

// found is one scanned address that answered on some port.
type found struct {
	IP     netip.Addr
	Port   int
	RTSP   bool
	Answer string // the RTSP status line, or why it is not RTSP
	MAC    string
}

// cameraHost is a camera's address as an IPv4 literal and its RTSP port (554 unless it names one).
func cameraHost(cam config.Camera) (netip.Addr, int, bool) {
	host, port := strings.TrimSpace(cam.IP), 554
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		port, _ = strconv.Atoi(p)
	}
	a, err := netip.ParseAddr(host)
	if err != nil || !a.Is4() {
		return netip.Addr{}, 0, false
	}
	return a, port, true
}

// ports is 554 and every other port a camera's address names, in that order.
func ports(cams []config.Camera) []int {
	ports := []int{554}
	seen := map[int]bool{554: true}
	var extra []int
	for _, c := range cams {
		if _, p, ok := cameraHost(c); ok && !seen[p] {
			seen[p] = true
			extra = append(extra, p)
		}
	}
	sort.Ints(extra)
	return append(ports, extra...)
}

// scan probes every host on every port with cam test's TCP connect + RTSP OPTIONS (no login), at
// most d.InFlight at once, each bounded by d.Timeout. It returns the hosts that answered, in address
// order: on the first port (in ports order) that speaks RTSP, else the first that accepted TCP.
func scan(ctx context.Context, d Deps, hosts []netip.Addr, ports []int) []found {
	type target struct {
		host, port int
	}
	targets := make([]target, 0, len(hosts)*len(ports))
	for h := range hosts {
		for p := range ports {
			targets = append(targets, target{h, p})
		}
	}
	results := make([]*found, len(targets))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < min(d.InFlight, len(targets)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				t := targets[i]
				addr := netip.AddrPortFrom(hosts[t.host], uint16(ports[t.port]))
				answer, err := ProbeRTSP(ctx, d.Dial, addr.String(), (config.Camera{}).Stream(), d.Timeout)
				var notRTSP *NotRTSPError
				switch {
				case err == nil:
					results[i] = &found{IP: addr.Addr(), Port: int(addr.Port()), RTSP: true, Answer: answer}
				case errors.As(err, &notRTSP):
					results[i] = &found{IP: addr.Addr(), Port: int(addr.Port()), Answer: err.Error()}
				}
			}
		}()
	}
feed:
	for i := range targets {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	var out []found
	for h := range hosts {
		var best *found
		for p := range ports {
			r := results[h*len(ports)+p]
			if r != nil && (best == nil || r.RTSP && !best.RTSP) {
				best = r
			}
		}
		if best != nil {
			out = append(out, *best)
		}
	}
	return out
}

// AddrText is ip, or ip:port when the port is not RTSP's 554.
func AddrText(ip netip.Addr, port int) string {
	if port == 554 {
		return ip.String()
	}
	return netip.AddrPortFrom(ip, uint16(port)).String()
}

// Compare matches the answering devices with the camera list. Pure: no network, no file.
// A camera that does not answer at its address moves only by an exact MAC match with exactly one
// device that is no other camera's address and that no other camera claims; a camera without a stored
// MAC is never moved.
func Compare(cams []config.Camera, devs []found, inScan func(netip.Addr) bool) ([]Camera, []Device) {
	rtspAt := map[netip.Addr]int{}
	for i, d := range devs {
		if d.RTSP {
			rtspAt[d.IP] = i
		}
	}
	camAt := map[netip.Addr]string{}
	for _, c := range cams {
		if a, _, ok := cameraHost(c); ok {
			if _, dup := camAt[a]; !dup {
				camAt[a] = c.Name
			}
		}
	}
	owner := map[int]string{} // device index -> camera name, and its state
	ownerState := map[int]string{}
	claims := map[int][]int{} // device index -> cameras moving to it
	out := make([]Camera, len(cams))
	for ci, c := range cams {
		r := Camera{Name: c.Name, Address: c.IP, MAC: c.MAC}
		a, _, ok := cameraHost(c)
		switch {
		case !ok:
			r.State, r.Note = "unchecked", "not an IPv4 address; not checked (cam test checks it)"
		case !inScan(a):
			r.State, r.Note = "unchecked", "outside the scanned subnets; not checked"
		default:
			if di, ok := rtspAt[a]; ok {
				r.State = "known"
				owner[di], ownerState[di] = c.Name, "known"
				if m := devs[di].MAC; c.MAC != "" && m != "" && m != c.MAC {
					r.Note = fmt.Sprintf("answers with MAC %s, not the stored one: another device may hold this address", m)
				}
				break
			}
			if c.MAC == "" {
				r.State, r.Note = "missing", "does not answer; no MAC stored, so a move cannot be followed: run cam discover --save-macs while it answers"
				break
			}
			var match []int
			for di, d := range devs {
				if d.RTSP && d.MAC == c.MAC {
					match = append(match, di)
				}
			}
			switch {
			case len(match) == 0:
				r.State, r.Note = "missing", "does not answer, and no device with its MAC answers in the scanned subnets"
			case len(match) > 1:
				r.State, r.Note = "ambiguous", fmt.Sprintf("does not answer; %d devices answer with its MAC: nothing is changed", len(match))
				for _, di := range match {
					r.Candidates = append(r.Candidates, AddrText(devs[di].IP, devs[di].Port))
				}
			default:
				d := devs[match[0]]
				r.Found = AddrText(d.IP, d.Port)
				if other, taken := camAt[d.IP]; taken {
					r.State, r.Note = "ambiguous", fmt.Sprintf("does not answer; its MAC answers at %s, which is the address of %q: nothing is changed", r.Found, other)
					r.Candidates, r.Found = []string{r.Found}, ""
					break
				}
				r.State = "moved"
				r.Command = fmt.Sprintf("holocron cam set %q --ip %s", c.Name, r.Found)
				claims[match[0]] = append(claims[match[0]], ci)
			}
		}
		out[ci] = r
	}
	for di, cs := range claims {
		if len(cs) == 1 {
			owner[di], ownerState[di] = cams[cs[0]].Name, "moved"
			continue
		}
		for _, ci := range cs {
			r := &out[ci]
			r.State, r.Note, r.Command = "ambiguous", fmt.Sprintf("does not answer; its MAC answers at %s, which %d cameras of the list claim: nothing is changed", r.Found, len(cs)), ""
			r.Candidates, r.Found = []string{r.Found}, ""
		}
	}
	for _, r := range out {
		if r.State != "ambiguous" {
			continue
		}
		for _, cand := range r.Candidates {
			for di, d := range devs {
				if AddrText(d.IP, d.Port) == cand && ownerState[di] == "" {
					owner[di], ownerState[di] = r.Name, "ambiguous"
				}
			}
		}
	}
	names := map[string]bool{}
	for _, c := range cams {
		names[strings.ToLower(c.Name)] = true
	}
	devOut := make([]Device, len(devs))
	for di, d := range devs {
		r := Device{IP: d.IP.String(), Port: d.Port, MAC: d.MAC, Camera: owner[di], State: ownerState[di]}
		switch {
		case !d.RTSP:
			r.State, r.Camera, r.Note = "open", "", d.Answer
		case r.State == "":
			r.State, r.Answer = "new", d.Answer
			name := suggestName(d.IP, names)
			names[strings.ToLower(name)] = true
			r.Suggested = name
			r.Command = fmt.Sprintf("holocron cam add --name %q --ip %s --quality stream1", name, AddrText(d.IP, d.Port))
			if d.MAC != "" {
				r.Command += " --mac " + d.MAC
			}
		default:
			r.Answer = d.Answer
		}
		devOut[di] = r
	}
	return out, devOut
}

// suggestName is "Camera <last octet>", or "Camera <third>-<last>" when that name is taken.
func suggestName(ip netip.Addr, taken map[string]bool) string {
	b := ip.As4()
	name := fmt.Sprintf("Camera %d", b[3])
	if taken[strings.ToLower(name)] {
		name = fmt.Sprintf("Camera %d-%d", b[2], b[3])
	}
	return name
}

// Changes lists the edits: the new address of each moved camera, and the learned MAC of each
// camera that answers at its address and has none stored (a different stored MAC is never replaced).
func Changes(cams []config.Camera, rows []Camera, devs []found) []Change {
	out := []Change{}
	for i, r := range rows {
		switch r.State {
		case "moved":
			out = append(out, Change{Camera: r.Name, Field: "IP", From: cams[i].IP, To: r.Found})
		case "known":
			if cams[i].MAC != "" {
				continue
			}
			a, _, _ := cameraHost(cams[i])
			for _, d := range devs {
				if d.RTSP && d.IP == a && d.MAC != "" {
					out = append(out, Change{Camera: r.Name, Field: "MAC", From: "", To: d.MAC})
				}
			}
		}
	}
	return out
}

// StillApplies says whether a change of an earlier report still fits the camera list: the camera
// holds the value the scan saw and, for a new address, no other camera has taken it.
func StillApplies(cams []config.Camera, ch Change) bool {
	i := slices.IndexFunc(cams, func(c config.Camera) bool { return c.Name == ch.Camera })
	if i < 0 {
		return false
	}
	if ch.Field == "MAC" {
		return cams[i].MAC == ch.From
	}
	to, _, _ := cameraHost(config.Camera{IP: ch.To})
	for j, c := range cams {
		if a, _, ok := cameraHost(c); ok && j != i && a == to {
			return false
		}
	}
	return cams[i].IP == ch.From
}

// Apply writes the changes the flags allow into the camera list at path, through cam set's helper
// (validated, atomic, other fields kept), and marks each applied or failed. It returns how many failed.
func Apply(path string, changes []Change, apply, saveMACs bool) int {
	failed := 0
	for i := range changes {
		ch := &changes[i]
		var change app.CameraChange
		switch {
		case ch.Field == "IP" && apply:
			change.IP = &ch.To
		case ch.Field == "MAC" && saveMACs:
			change.MAC = &ch.To
		default:
			continue
		}
		if _, err := app.SetCamera(path, ch.Camera, change, nil); err != nil {
			ch.Error = err.Error()
			failed++
			continue
		}
		ch.Applied = true
	}
	return failed
}

// NotRTSPError is a probe whose TCP connect succeeded but whose RTSP OPTIONS did not get an RTSP
// answer: something listens there, not a camera (cam discover's "port open, not RTSP").
type NotRTSPError struct{ msg string }

func (e *NotRTSPError) Error() string { return e.msg }

// ProbeRTSP connects to addr through dial and sends RTSP OPTIONS for stream without a login; it
// returns the status line. A *NotRTSPError means the connect worked and RTSP did not.
func ProbeRTSP(ctx context.Context, dial Dialer, addr, stream string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("TCP %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	url := "rtsp://" + addr + "/" + stream
	if _, err := fmt.Fprintf(conn, "OPTIONS %s RTSP/1.0\r\nCSeq: 1\r\nUser-Agent: holocron\r\n\r\n", url); err != nil {
		return "", &NotRTSPError{fmt.Sprintf("RTSP OPTIONS: %v", err)}
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", &NotRTSPError{fmt.Sprintf("TCP %s open, but no RTSP answer: %v", addr, err)}
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "RTSP/") {
		return "", &NotRTSPError{fmt.Sprintf("TCP %s open, but it does not speak RTSP (%q)", addr, line)}
	}
	return line, nil
}
