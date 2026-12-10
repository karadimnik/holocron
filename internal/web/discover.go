package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"holocron/internal/discover"
)

// Find cameras on the network (the Settings screen): POST /api/admin/discover runs the scan of
// `holocron cam discover` and keeps its report; .../fix and .../macs write the changes of that kept
// report, as --apply and --save-macs do. The page never names an address to write. All three are
// POSTs, so a view-only listener refuses them.

// discoverState is the one scan at a time and the last report.
type discoverState struct {
	running sync.Mutex
	mu      sync.Mutex
	last    *discover.Report
}

func (s *discoverState) report() *discover.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *discoverState) keep(r *discover.Report) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = r
}

// handleAdminDiscover runs on the request's own context (not actionCtx), so the probes stop when
// the browser goes away.
func (a *API) handleAdminDiscover(w http.ResponseWriter, r *http.Request) {
	t, ok := a.tools(w)
	if !ok {
		return
	}
	if !a.discovery.running.TryLock() {
		writeAPIError(w, http.StatusConflict, "a scan is already running; wait for it to finish")
		return
	}
	defer a.discovery.running.Unlock()
	rep, err := t.Discover(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return // the browser is gone: nobody to answer
		}
		var de *discover.Error
		if errors.As(err, &de) {
			msg := de.Msg
			if len(de.Considered) > 0 {
				msg += "\nThe networks of this PC:\n" + discover.ConsiderationLines(de.Considered)
			}
			writeAPIError(w, http.StatusConflict, strings.TrimRight(msg, "\n")+"\nTo choose the network: holocron cam discover --subnet 192.168.1.0/24")
			return
		}
		adminFailed(w, err)
		return
	}
	setTarget(r, strings.Join(rep.Subnets, ","))
	a.discovery.keep(rep)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}

func (a *API) handleAdminDiscoverFix(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Camera string `json:"camera"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	setTarget(r, cleanLoggedName(req.Camera))
	a.applyDiscovered(w, r, "IP", req.Camera)
}

func (a *API) handleAdminDiscoverMACs(w http.ResponseWriter, r *http.Request) {
	setTarget(r, "cameras")
	a.applyDiscovered(w, r, "MAC", "")
}

// applyDiscovered writes the not yet applied changes of field (of one camera when named) from the
// last report.
func (a *API) applyDiscovered(w http.ResponseWriter, r *http.Request, field, camera string) {
	t, ok := a.tools(w)
	if !ok {
		return
	}
	unlock, ok := a.exclusive(w)
	if !ok {
		return
	}
	defer unlock()
	var picked []discover.Change
	var at []int
	last := a.discovery.report()
	if last != nil {
		for i, ch := range last.Changes {
			if ch.Field == field && !ch.Applied && (camera == "" || ch.Camera == camera) {
				picked, at = append(picked, ch), append(at, i)
			}
		}
	}
	if len(picked) == 0 {
		writeAPIError(w, http.StatusConflict, "the last scan has no such change left to write; scan again")
		return
	}
	done, message, err := t.ApplyDiscovered(actionCtx(r), picked)
	if err != nil {
		adminFailed(w, err)
		return
	}
	next := *last
	next.Changes = append([]discover.Change(nil), last.Changes...)
	var failed []string
	for i, ch := range done {
		next.Changes[at[i]] = ch
		if !ch.Applied {
			failed = append(failed, fmt.Sprintf("%s: %s", ch.Camera, ch.Error))
		}
	}
	a.discovery.keep(&next)
	if len(failed) > 0 {
		writeAPIError(w, http.StatusConflict, strings.TrimSpace("not written: "+strings.Join(failed, "; ")+"\n"+message))
		return
	}
	adminDone(w, message, map[string]any{"changes": done})
}

// discoverTools is the part of AdminTools behind these routes.
type discoverTools interface {
	// Discover is `holocron cam discover` without flags: it scans and compares, and writes nothing.
	Discover(ctx context.Context) (*discover.Report, error)
	// ApplyDiscovered writes changes of a report through the path of --apply and --save-macs,
	// returning them marked applied or failed. A change whose camera was edited since the scan fails.
	ApplyDiscovered(ctx context.Context, changes []discover.Change) (done []discover.Change, message string, err error)
}
