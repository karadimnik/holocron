package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"holocron/internal/archive"
	"holocron/internal/cli"
	"holocron/internal/config"
	"holocron/internal/relay"
	"holocron/internal/secrets"
)

// A camera may have its own login, kept only in the secrets store under camera.<key>.user and
// camera.<key>.password; a camera without both uses the shared login (camera.user,
// camera.password or the environment variables). Nothing of it is ever in cameras.json.

// CameraLoginKey is the <key> of a camera's secret names: its relay path name (the safe name
// lowercased, letters and digits only), or "id-<hash of the name>" when the name has none or the
// path name is too long.
func CameraLoginKey(name string) string {
	if p, err := relay.PathName(name); err == nil && len(p) <= secrets.MaxCameraKeyLen {
		return p
	}
	safe, err := archive.SafeName(name)
	if err != nil {
		safe = name
	}
	sum := sha256.Sum256([]byte(strings.ToLower(safe)))
	return "id-" + hex.EncodeToString(sum[:8])
}

// LoginState says which login a camera uses.
type LoginState int

const (
	LoginShared LoginState = iota // nothing of its own: the shared login
	LoginOwn                      // its own user name and password
	LoginHalf                     // only one of the two is stored: the shared login
)

func (s LoginState) String() string {
	switch s {
	case LoginOwn:
		return "own"
	case LoginHalf:
		return "half"
	}
	return "shared"
}

// CameraLoginStates reads the names of the store (never a value) and says, for each camera name,
// which login it uses; orphans are the stored per-camera names that belong to none of them.
func CameraLoginStates(p secrets.Provider, names []string) (states map[string]LoginState, orphans []string, err error) {
	stored, err := p.List()
	if err != nil {
		return nil, nil, err
	}
	have := map[string]bool{}
	for _, n := range stored {
		have[n] = true
	}
	states, used := map[string]LoginState{}, map[string]bool{}
	for _, name := range names {
		user, pass := secrets.CameraLoginNames(CameraLoginKey(name))
		used[user], used[pass] = true, true
		switch {
		case have[user] && have[pass]:
			states[name] = LoginOwn
		case have[user] || have[pass]:
			states[name] = LoginHalf
		default:
			states[name] = LoginShared
		}
	}
	for _, n := range stored {
		if secrets.IsCameraLoginName(n) && n != secrets.CameraUserName && n != secrets.CameraPasswordName && !used[n] {
			orphans = append(orphans, n)
		}
	}
	return states, orphans, nil
}

// LoginChange is what an edit asks of one camera's own login. The zero value keeps it; Clear
// removes it (back to the shared login); User or Password replace that value.
type LoginChange struct {
	User, Password string
	Clear          bool
}

// maxLoginBytes is the store's value limit (as `holocron secret set`).
const maxLoginBytes = 4096

func (c LoginChange) check() error {
	if c.Clear && (c.User != "" || c.Password != "") {
		return errors.New("either set a login or go back to the shared one, not both")
	}
	for _, v := range []string{c.User, c.Password} {
		if len(v) > maxLoginBytes || strings.ContainsAny(v, "\r\n\x00") {
			return fmt.Errorf("a user name or password is one line of at most %d bytes", maxLoginBytes)
		}
	}
	return nil
}

// Logins lets a camera edit move, remove and set the cameras' own logins. A nil *Logins leaves the
// store alone (and refuses a LoginChange). Open is called only for an edit that needs the store.
type Logins struct {
	Open func() (secrets.Provider, error)

	// Set by the edit:
	Written bool     // a stored value was added, replaced or removed
	Changed bool     // the login of a camera that was already there was set or cleared on request
	Notes   []string // what the caller should tell the operator
}

// loginCamera is one camera of the list after an edit. origin is its name before the edit, empty
// for a new camera; row is its place in the request, for a refusal.
type loginCamera struct {
	name, origin string
	row          int
	change       LoginChange
}

// loginIncomplete is a refused LoginChange: which camera, and why.
type loginIncomplete struct {
	row int
	msg string
}

func (e *loginIncomplete) Error() string { return e.msg }
func (e *loginIncomplete) Unwrap() error { return cli.ErrRefused }

type storedLogin struct{ user, password string }

// editWith saves cameras.json (save) and keeps the stored logins with their cameras: before holds
// the camera names before the edit, after the cameras it leaves. New values are stored before the
// file is saved, so a supervisor that reads the new list finds them; values no camera uses any
// more are removed after it. A failure before or in save leaves the store as it was.
func (l *Logins) editWith(before []string, after []loginCamera, save func() error) error {
	asked := false
	for _, c := range after {
		if c.change == (LoginChange{}) {
			continue
		}
		asked = true
		if l == nil || l.Open == nil {
			return cli.Refuse("this edit cannot reach the secrets store")
		}
		if err := c.change.check(); err != nil {
			return &loginIncomplete{c.row, fmt.Sprintf("%s: %v", c.name, err)}
		}
	}
	moved := slices.ContainsFunc(before, func(old string) bool {
		return !slices.ContainsFunc(after, func(c loginCamera) bool {
			return c.origin == old && CameraLoginKey(c.name) == CameraLoginKey(old)
		})
	})
	if l == nil || l.Open == nil || !asked && !moved {
		return save()
	}
	p, err := l.Open()
	if err != nil {
		if asked {
			return cli.Refuse("cannot open the secrets store: %v", err)
		}
		// a store that cannot be opened holds no login this product could use
		l.Notes = append(l.Notes, fmt.Sprintf("The secrets store cannot be opened (%v), so no camera login was moved or removed.", err))
		return save()
	}
	names, err := p.List()
	if err != nil {
		return cli.Refuse("cannot read the secrets store, so the camera logins cannot follow this edit: %v", err)
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}

	// what is stored now, for every key the edit touches
	was := map[string]storedLogin{}
	read := func(key string) error {
		if _, done := was[key]; done {
			return nil
		}
		var s storedLogin
		userName, passName := secrets.CameraLoginNames(key)
		for _, f := range []struct {
			name string
			dst  *string
		}{{userName, &s.user}, {passName, &s.password}} {
			if !have[f.name] {
				continue
			}
			v, err := p.Get(f.name)
			if err != nil && !errors.Is(err, secrets.ErrNotFound) {
				return cli.Refuse("cannot read %s from the secrets store: %v", f.name, err)
			}
			*f.dst = v
		}
		was[key] = s
		return nil
	}
	oldKeys := map[string]bool{} // keys the cameras had before the edit
	for _, old := range before {
		key := CameraLoginKey(old)
		if err := read(key); err != nil {
			return err
		}
		oldKeys[key] = true
	}
	for _, c := range after {
		if err := read(CameraLoginKey(c.name)); err != nil {
			return err
		}
	}

	// what each key should hold afterwards
	want, owner := map[string]storedLogin{}, map[string]loginCamera{}
	for _, c := range after {
		key := CameraLoginKey(c.name)
		var s storedLogin
		switch {
		case c.origin != "":
			s = was[CameraLoginKey(c.origin)]
		case !oldKeys[key]: // a new camera adopts what `secret set` stored for it beforehand
			s = was[key]
		}
		switch {
		case c.change.Clear:
			s = storedLogin{}
		case c.change != (LoginChange{}):
			if c.change.User != "" {
				s.user = c.change.User
			}
			if c.change.Password != "" {
				s.password = c.change.Password
			}
			if s.user == "" || s.password == "" {
				return &loginIncomplete{c.row, fmt.Sprintf("%s: a camera's own login needs both a user name and a password", c.name)}
			}
		}
		if other, shared := owner[key]; shared && (s != storedLogin{} || want[key] != storedLogin{}) {
			return &loginIncomplete{c.row, fmt.Sprintf("%s and %s would share one stored login (%q); rename one of them", other.name, c.name, key)}
		}
		owner[key], want[key] = c, s
		if c.origin != "" && c.change != (LoginChange{}) {
			l.Changed = l.Changed || s != was[CameraLoginKey(c.origin)]
		}
	}
	for key := range oldKeys {
		if _, used := want[key]; !used {
			want[key] = storedLogin{}
		}
	}

	var puts, drops []struct{ name, value, old string }
	for _, key := range sortedKeys(want) {
		userName, passName := secrets.CameraLoginNames(key)
		for _, f := range []struct{ name, new, old string }{{userName, want[key].user, was[key].user}, {passName, want[key].password, was[key].password}} {
			switch {
			case f.new == f.old:
			case f.new == "":
				drops = append(drops, struct{ name, value, old string }{f.name, "", f.old})
			default:
				puts = append(puts, struct{ name, value, old string }{f.name, f.new, f.old})
			}
		}
	}
	if len(puts)+len(drops) == 0 {
		return save()
	}
	if p.Backend() == secrets.BackendEnv {
		if asked {
			return cli.Refuse("the env secrets store is read only: set HOLOCRON_SECRET_CAMERA_<KEY>_USER and _PASSWORD in the environment instead")
		}
		l.Notes = append(l.Notes, "The camera logins come from environment variables, which this edit cannot rename or remove: do that yourself.")
		return save()
	}

	done := 0
	undo := func() {
		for _, w := range puts[:done] {
			if w.old == "" {
				_ = p.Delete(w.name)
			} else {
				_ = p.Put(w.name, w.old)
			}
		}
	}
	for _, w := range puts {
		if err := p.Put(w.name, w.value); err != nil {
			undo()
			return cli.Refuse("cannot store %s: %v", w.name, err)
		}
		done++
	}
	if err := save(); err != nil {
		undo()
		return err
	}
	l.Written = true
	for _, w := range drops {
		if err := p.Delete(w.name); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			l.Notes = append(l.Notes, fmt.Sprintf("Could not remove %s (%v): run holocron secret delete %s.", w.name, err, w.name))
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// cameraNames are the names of a camera list.
func cameraNames(list []config.Camera) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Name
	}
	return out
}
