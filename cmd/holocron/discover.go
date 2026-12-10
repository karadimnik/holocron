package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"

	"holocron/internal/discover"
)

func newDiscoverDeps(e *env) discover.Deps {
	d := discover.System()
	if e.discover != nil {
		e.discover(&d)
	}
	return d
}

func cmdCamDiscover(ctx context.Context, e *env) error {
	fs := newFlags(e, "cam discover")
	var subnets []string
	fs.Func("subnet", "a private IPv4 subnet to scan, CIDR (repeatable; default: the LAN this host is on, found by its default route)", func(s string) error { subnets = append(subnets, s); return nil })
	saveMACs := fs.Bool("save-macs", false, "store the MAC of each camera that answers at its address (without it: a dry run)")
	apply := fs.Bool("apply", false, "set the new address of each camera that moved (without it: a dry run)")
	pos, err := parseFlags(fs, e.args)
	if err != nil {
		return err
	}
	if err := wantArgs("cam discover", pos, 0, 0); err != nil {
		return err
	}
	d := newDiscoverDeps(e)
	rep, err := discover.Run(ctx, d, subnets, e.paths.Cameras, func(rep *discover.Report) {
		if e.json {
			return
		}
		if len(rep.Considered) > 0 {
			fmt.Fprintf(e.out, "no --subnet given; the networks of this host:\n%s", discover.ConsiderationLines(rep.Considered))
		}
		fmt.Fprintf(e.out, "scanning %s: %d address(es), TCP %s, %d ms each, %d at a time\n", strings.Join(rep.Subnets, ", "), rep.Addresses, joinInts(rep.Ports), d.Timeout.Milliseconds(), d.InFlight)
	})
	var de *discover.Error
	switch {
	case errors.As(err, &de) && de.Usage:
		return usageErr("holocron cam discover: %s", de.Msg)
	case errors.As(err, &de) && de.Refused:
		return failed("holocron cam discover: %s\nthe networks of this host:\n%spass --subnet (repeatable) to choose, for example --subnet 192.168.1.0/24", de.Msg, discover.ConsiderationLines(de.Considered))
	case errors.As(err, &de):
		return failed("holocron cam discover: %s: pass --subnet", de.Msg)
	case err != nil:
		return err
	}
	rep.DryRun = !*apply && !*saveMACs
	bad := discover.Apply(e.paths.Cameras, rep.Changes, *apply, *saveMACs)
	for _, ch := range rep.Changes {
		if ch.Applied {
			rep.Reload = reloadMessage(ctx, e)
			break
		}
	}
	if e.json {
		if err := printJSON(e.out, rep); err != nil {
			return err
		}
	} else {
		printDiscover(e.out, rep)
	}
	if bad > 0 {
		return quietFail("%d change(s) could not be written", bad)
	}
	return nil
}

// wrapLine prints text after first, breaking between words before column 80 and starting each
// further line with rest.
func wrapLine(w io.Writer, first, rest, text string) {
	line := first
	for i, word := range strings.Fields(text) {
		if i > 0 && len(line)+1+len(word) > 80 {
			fmt.Fprintln(w, line)
			line = rest + word
			continue
		}
		if i > 0 {
			line += " "
		}
		line += word
	}
	fmt.Fprintln(w, line)
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

// printDiscover is the text report: short lines (80 columns but for the commands to copy).
func printDiscover(w io.Writer, rep *discover.Report) {
	rtsp, open := 0, 0
	for _, d := range rep.Devices {
		if d.State == "open" {
			open++
		} else {
			rtsp++
		}
	}
	fmt.Fprintf(w, "done in %.1f s: %d RTSP device(s), %d port(s) open but not RTSP\n", float64(rep.DurationMs)/1000, rtsp, open)
	for _, n := range rep.Notes {
		wrapLine(w, "note: ", "      ", n)
	}
	if rep.NeighbourError != "" {
		wrapLine(w, "note: ", "      ", fmt.Sprintf("MAC addresses unknown (%s): moves cannot be followed", rep.NeighbourError))
	}
	fmt.Fprintln(w, "\nCAMERAS")
	if len(rep.Cameras) == 0 {
		fmt.Fprintln(w, "  (cameras.json lists none)")
	}
	for _, c := range rep.Cameras {
		fmt.Fprintf(w, "  %-9s %-20s %-21s %s\n", c.State, c.Name, c.Address, orDash(c.MAC))
		switch {
		case c.Found != "":
			fmt.Fprintf(w, "            now at %s\n", c.Found)
		case len(c.Candidates) > 0:
			fmt.Fprintf(w, "            its MAC answers at %s\n", strings.Join(c.Candidates, ", "))
		}
		if c.Note != "" && c.State != "moved" {
			wrapLine(w, "            ", "            ", c.Note)
		}
		if c.Command != "" {
			fmt.Fprintf(w, "            %s\n", c.Command)
		}
	}
	fmt.Fprintln(w, "\nDEVICES")
	if len(rep.Devices) == 0 {
		fmt.Fprintln(w, "  (none answered)")
	}
	for _, d := range rep.Devices {
		ip, _ := netip.ParseAddr(d.IP)
		fmt.Fprintf(w, "  %-9s %-21s %-17s %s\n", d.State, discover.AddrText(ip, d.Port), orDash(d.MAC), d.Camera)
		if d.State == "open" {
			fmt.Fprintln(w, "            port open, not RTSP: not a camera")
		}
		if d.Command != "" {
			fmt.Fprintf(w, "            %s\n", d.Command)
		}
	}
	fmt.Fprintln(w, "\nCHANGES")
	if len(rep.Changes) == 0 {
		fmt.Fprintln(w, "  none")
	}
	for _, ch := range rep.Changes {
		flag := map[string]string{"IP": "--apply", "MAC": "--save-macs"}[ch.Field]
		verb := "would set"
		switch {
		case ch.Error != "":
			verb = "FAILED to set"
		case ch.Applied:
			verb = "set"
		}
		fmt.Fprintf(w, "  %s %s %s %s -> %s", verb, ch.Camera, ch.Field, orDash(ch.From), ch.To)
		if !ch.Applied && ch.Error == "" {
			fmt.Fprintf(w, " (%s)", flag)
		}
		fmt.Fprintln(w)
		if ch.Error != "" {
			fmt.Fprintf(w, "    %s\n", ch.Error)
		}
	}
	pending := 0
	for _, ch := range rep.Changes {
		if !ch.Applied && ch.Error == "" {
			pending++
		}
	}
	if pending > 0 {
		fmt.Fprintf(w, "dry run: %d change(s) not written; run again with the flag shown\n", pending)
	}
	if rep.Reload != "" {
		fmt.Fprintln(w, rep.Reload)
	}
}
