package web

import (
	"log/slog"

	"holocron/internal/cli"
)

// serveEnv is what the handler constructors take beyond Config and the logger. The constructors
// accept it as options so the many callers that need none stay as they are.
type serveEnv struct {
	runner   *cli.Runner
	ctl      Controller
	launch   *HolocronLaunch
	settings SettingsWriter
	admin    AdminTools
	auth     *authService
	alerts   Alerter
	live     *liveHub // the live-view table both listeners share, so the admin sees every viewer
	reqLevel slog.Level
}

type serveOpt func(*serveEnv)

func newServeEnv(opts []serveOpt) serveEnv {
	e := serveEnv{reqLevel: slog.LevelInfo}
	for _, o := range opts {
		o(&e)
	}
	return e
}

func withLogs(src cli.LogSource) serveOpt {
	return func(e *serveEnv) { e.runner = cli.NewRunner(nil, src) }
}
func withController(c Controller) serveOpt   { return func(e *serveEnv) { e.ctl = c } }
func withLaunch(l *HolocronLaunch) serveOpt  { return func(e *serveEnv) { e.launch = l } }
func withSettings(w SettingsWriter) serveOpt { return func(e *serveEnv) { e.settings = w } }
func withAdmin(t AdminTools) serveOpt        { return func(e *serveEnv) { e.admin = t } }
func withAuth(a *authService) serveOpt       { return func(e *serveEnv) { e.auth = a } }
func withAlerts(al Alerter) serveOpt         { return func(e *serveEnv) { e.alerts = al } }
func withLive(h *liveHub) serveOpt           { return func(e *serveEnv) { e.live = h } }
func withRequestLevel(l slog.Level) serveOpt { return func(e *serveEnv) { e.reqLevel = l } }

// apply configures an API.
func (e serveEnv) apply(a *API) {
	if e.runner != nil {
		a.runner = e.runner
	}
	a.ctlFixed, a.launch, a.settings, a.admin, a.auth = e.ctl, e.launch, e.settings, e.admin, e.auth
	a.alerts = e.alerts
	if e.live != nil {
		a.live = e.live
	}
}
