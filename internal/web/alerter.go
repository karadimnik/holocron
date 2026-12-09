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

// accountAlert raises id 141 when the Admin tab created an account (any role) or made one an
// admin, naming the acting user, the role and the client address.
func (a *API) accountAlert(r *http.Request, what, name, role string) {
	role = strings.ToLower(strings.TrimSpace(role))
	from := peerAddr(r)
	if a.auth != nil {
		from, _ = a.auth.clientIP(r)
	}
	raise(a.alerts, alerts.Event{ID: alerts.IDAccountChanged, Severity: alerts.Warning,
		Title:   role + " account " + what + ": " + name,
		Message: fmt.Sprintf("%s %s the %s account %q from %s", actorOf(r), what, role, name, from)})
}
