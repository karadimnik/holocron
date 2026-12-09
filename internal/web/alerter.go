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

// newNetworkAlert raises id 142 (opt-in, alerts.newNetwork) for a session used from a new address:
// alert only, the session stays valid. first is false when this session already alerted for the
// network class, which keeps a moving phone to at most one alert per class.
func (a *authService) newNetworkAlert(user, from, class string, sess Session, first bool) {
	if !a.alertNewNetwork || !first {
		return
	}
	opened := "an unknown address"
	if sess.CreatedFrom != "" {
		opened = sess.CreatedFrom + " (" + sess.CreatedNet + ")"
	}
	raise(a.alerts, alerts.Event{ID: alerts.IDNewNetwork, Severity: alerts.Warning,
		Title:   "sign-in session used from a new " + class + " address: " + user,
		Message: fmt.Sprintf("a session of %q, opened from %s, was used from %s (%s network); the session stays valid", user, opened, from, class)})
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
