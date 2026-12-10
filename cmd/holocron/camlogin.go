package main

import (
	"bufio"
	"fmt"
	"os"

	"holocron/internal/app"
	"holocron/internal/secrets"
)

// A camera's own login on the command line and for the Settings page (internal/app Logins). With a
// configuration that cannot be read the store is not guessed: nothing is stored, and a rename or
// removal says that no login followed.

func openCameraStore(e *env) (secrets.Provider, error) {
	if err := e.needConfig(); err != nil {
		return nil, err
	}
	return openSecrets(e)
}

func cameraLogins(e *env) *app.Logins {
	return &app.Logins{Open: func() (secrets.Provider, error) { return openCameraStore(e) }}
}

// loginStates is each camera's "own", "shared" or "half" by name (names only are read from the
// store); nil when the store cannot be read.
func loginStates(e *env, names []string) map[string]string {
	p, err := openCameraStore(e)
	if err != nil {
		return nil
	}
	states, _, err := app.CameraLoginStates(p, names)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(states))
	for name, s := range states {
		out[name] = s.String()
	}
	return out
}

// loginLine says which login a camera uses; "" when unknown.
func loginLine(name, state string) string {
	user, pass := secrets.CameraLoginNames(app.CameraLoginKey(name))
	switch state {
	case "own":
		return fmt.Sprintf("own (stored as %s and %s)", user, pass)
	case "half":
		return fmt.Sprintf("shared (only one of %s and %s is stored: store both, or holocron cam set %q --shared-login)", user, pass, name)
	case "shared":
		return "shared"
	}
	return ""
}

func printNotes(e *env, logins *app.Logins) {
	for _, n := range logins.Notes {
		fmt.Fprintln(e.out, n)
	}
}

// loginInput reads a user name and a password from standard input: two lines of a pipe or file, or
// typed at two prompts without echo.
func (e *env) loginInput() (user, password string, err error) {
	if f, isFile := e.stdin.(*os.File); !isFile || !isTerminal(f) {
		e.stdin = bufio.NewReader(e.stdin) // both reads share one buffer
	}
	if user, err = e.secretInput("Camera user name (not shown): ", maxSecretBytes); err != nil {
		return "", "", err
	}
	if password, err = e.secretInput("Camera password (not shown): ", maxSecretBytes); err != nil {
		return "", "", err
	}
	e.lg.Redactor().Register(user)
	e.lg.Redactor().Register(password)
	return user, password, nil
}
