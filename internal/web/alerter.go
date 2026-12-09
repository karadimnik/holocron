package web

import (
	"fmt"
	"net/http"
	"strings"

	"holocron/internal/alerts"
)

// Alerter is what the web role raises its alerts through: *alerts.Dispatcher. Nil means none.
type Alerter interface{ Raise(alerts.Event) }

func raise(al Alerter, ev alerts.Event) {
	if al != nil {
		al.Raise(ev)
	}
}

// accountAlert raises id 141 when the Admin tab created an account or made one an admin, naming
// the acting user and the client address. A viewer account made by an admin is not an alert.
func (a *API) accountAlert(r *http.Request, what, name, role string) {
	if !strings.EqualFold(strings.TrimSpace(role), roleAdmin) {
		return
	}
	from := peerAddr(r)
	if a.auth != nil {
		from, _ = a.auth.clientIP(r)
	}
	raise(a.alerts, alerts.Event{ID: alerts.IDAccountChanged, Severity: alerts.Warning,
		Title:   "admin account " + what + ": " + name,
		Message: fmt.Sprintf("%s %s admin account %q from %s", actorOf(r), what, name, from)})
}
