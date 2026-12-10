package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"holocron/internal/cli"
	"holocron/internal/config"
	"holocron/internal/relay"
	"holocron/internal/secrets"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCameraLoginKey(t *testing.T) {
	for _, name := range []string{"Front Door", "front door", "Gate-2_north", strings.Repeat("a", secrets.MaxCameraKeyLen)} {
		path, err := relay.PathName(name)
		if err != nil || CameraLoginKey(name) != path {
			t.Errorf("%q: key %q, relay path %q %v", name, CameraLoginKey(name), path, err)
		}
	}
	// a name with no letter or digit of a path, or a very long one, gets a hash
	for _, name := range []string{"Είσοδος", strings.Repeat("a", secrets.MaxCameraKeyLen+1)} {
		key := CameraLoginKey(name)
		user, pass := secrets.CameraLoginNames(key)
		if !strings.HasPrefix(key, "id-") || !secrets.ValidName(user) || !secrets.ValidName(pass) {
			t.Errorf("%q: key %q", name, key)
		}
	}
}

// A camera's own login wins over the shared one, from the environment or the store; half of one
// does not count.
func TestCameraCredentialOwnThenShared(t *testing.T) {
	t.Setenv("HOLOCRON_SECRET_KEY", "")
	cfg := fileStoreConfig(t)
	red := &recordingRedactor{}
	p, err := OpenSecrets(cfg, plat, nil)
	must(t, err)
	must(t, p.Put(secrets.CameraUserName, "shared-user"))
	must(t, p.Put(secrets.CameraPasswordName, "shared-pass-1"))
	user, pass := secrets.CameraLoginNames("frontdoor")
	env := map[string]string{}
	c, err := CredentialsWith(cfg, plat, func(k string) string { return env[k] }, red)
	must(t, err)
	front, back := config.Camera{Name: "Front Door"}, config.Camera{Name: "Back"}
	want := func(cam config.Camera, u, pw string) {
		t.Helper()
		gu, gp, err := c.CameraCredential(cam)
		if err != nil || gu != u || gp != pw {
			t.Errorf("%s: %q %q %v, want %q %q", cam.Name, gu, gp, err, u, pw)
		}
	}
	want(front, "shared-user", "shared-pass-1")
	must(t, p.Put(user, "front-user"))
	want(front, "shared-user", "shared-pass-1") // half
	must(t, p.Put(pass, "front-pass-1"))
	want(front, "front-user", "front-pass-1")
	want(back, "shared-user", "shared-pass-1")
	env[EnvCameraUser], env[EnvCameraPassword] = "env-user", "env-pass"
	want(front, "front-user", "front-pass-1")
	want(back, "env-user", "env-pass")
	for _, v := range []string{"front-user", "front-pass-1"} {
		if !strings.Contains(strings.Join(red.got, "\n"), v) {
			t.Errorf("%q was not registered with the redactor: %v", v, red.got)
		}
	}

	// a store that fails to answer: an error, unless the shared login needs no store
	must(t, os.WriteFile(cfg.Secrets.File, []byte("not a store"), 0o600))
	want(front, "env-user", "env-pass")
	clear(env)
	if _, _, err := c.CameraCredential(front); err == nil || !errors.Is(err, secrets.ErrFormat) {
		t.Errorf("a broken store: %v", err)
	}
}

func TestCameraCredentialFromEnvBackend(t *testing.T) {
	cfg := config.Defaults(plat)
	cfg.Secrets = config.Secrets{Backend: "env"}
	t.Setenv("HOLOCRON_SECRET_CAMERA_FRONT_USER", "front-user")
	t.Setenv("HOLOCRON_SECRET_CAMERA_FRONT_PASSWORD", "front-pass-1")
	c, err := CredentialsWith(cfg, plat, func(string) string { return "" }, nil)
	must(t, err)
	if u, p, err := c.CameraCredential(config.Camera{Name: "Front"}); err != nil || u != "front-user" || p != "front-pass-1" {
		t.Fatalf("%q %q %v", u, p, err)
	}
}

type loginRig struct {
	t     *testing.T
	path  string
	store secrets.Provider
}

func newLoginRig(t *testing.T) *loginRig {
	t.Helper()
	t.Setenv("HOLOCRON_SECRET_KEY", "")
	p, err := OpenSecrets(fileStoreConfig(t), plat, nil)
	must(t, err)
	r := &loginRig{t: t, path: filepath.Join(t.TempDir(), "cameras.json"), store: p}
	must(t, os.WriteFile(r.path, []byte(`[{"Name":"Front","IP":"192.0.2.10"},{"Name":"Back","IP":"192.0.2.11"}]`), 0o644))
	return r
}

func (r *loginRig) logins() *Logins {
	return &Logins{Open: func() (secrets.Provider, error) { return r.store, nil }}
}

// stored is "name=value" of every per-camera secret, sorted.
func (r *loginRig) stored() string {
	r.t.Helper()
	names, err := r.store.List()
	must(r.t, err)
	var out []string
	for _, n := range names {
		v, err := r.store.Get(n)
		must(r.t, err)
		out = append(out, n+"="+v)
	}
	return strings.Join(out, " ")
}

func (r *loginRig) want(stored string) {
	r.t.Helper()
	if got := r.stored(); got != stored {
		r.t.Errorf("stored %q, want %q", got, stored)
	}
}

func (r *loginRig) file() string {
	b, err := os.ReadFile(r.path)
	must(r.t, err)
	return string(b)
}

func TestCameraEditsCarryTheLogin(t *testing.T) {
	r := newLoginRig(t)
	set := func(name string, ch CameraChange) *Logins {
		t.Helper()
		l := r.logins()
		_, err := SetCamera(r.path, name, ch, l)
		must(t, err)
		return l
	}
	if l := set("Front", CameraChange{Login: LoginChange{User: "fu", Password: "fp"}}); !l.Written || !l.Changed {
		t.Errorf("set: %+v", l)
	}
	r.want("camera.front.password=fp camera.front.user=fu")
	set("Front", CameraChange{Login: LoginChange{Password: "fp2"}})
	r.want("camera.front.password=fp2 camera.front.user=fu")

	name := "Gate"
	set("Front", CameraChange{Name: &name})
	r.want("camera.gate.password=fp2 camera.gate.user=fu")
	if strings.Contains(r.file(), "fp2") || strings.Contains(r.file(), "fu\"") {
		t.Errorf("a login is in cameras.json: %s", r.file())
	}

	// a new camera does not take over a removed one's login
	l := r.logins()
	_, err := RemoveCamera(r.path, "Gate", l)
	must(t, err)
	r.want("")

	// half a login is refused and nothing is written
	before := r.file()
	_, err = SetCamera(r.path, "Back", CameraChange{Login: LoginChange{User: "only"}}, r.logins())
	if !errors.Is(err, cli.ErrRefused) || r.file() != before {
		t.Errorf("half a login: %v", err)
	}
	r.want("")

	set("Back", CameraChange{Login: LoginChange{User: "bu", Password: "bp"}})
	set("Back", CameraChange{Login: LoginChange{Clear: true}})
	r.want("")
}

func TestPutCamerasLogins(t *testing.T) {
	r := newLoginRig(t)
	row := func(orig, name string, login LoginChange) CameraRow {
		ip := map[string]string{"Front": "192.0.2.10", "Back": "192.0.2.11"}[name]
		if ip == "" {
			ip = "192.0.2.12"
		}
		return CameraRow{OriginalName: orig, Name: name, IP: ip, Login: login}
	}
	put := func(wantChanged int, rows ...CameraRow) {
		t.Helper()
		n, err := PutCameras(r.path, rows, r.logins())
		must(t, err)
		if n != wantChanged {
			t.Errorf("changed %d, want %d", n, wantChanged)
		}
	}
	before := r.file()
	put(1, row("Front", "Front", LoginChange{User: "fu", Password: "fp"}), row("Back", "Back", LoginChange{}))
	if r.file() != before {
		t.Errorf("a login-only save rewrote cameras.json: %s", r.file())
	}
	put(0, row("Front", "Front", LoginChange{User: "fu", Password: "fp"}), row("Back", "Back", LoginChange{}))
	put(0, row("Front", "Front", LoginChange{}), row("Back", "Back", LoginChange{}))

	// swapped names swap the logins with them
	put(2, row("Front", "Back", LoginChange{}), row("Back", "Front", LoginChange{}))
	r.want("camera.back.password=fp camera.back.user=fu")

	// half a login on a new camera names its row, and nothing is written
	before = r.file()
	_, err := PutCameras(r.path, []CameraRow{row("Back", "Back", LoginChange{}), row("Front", "Front", LoginChange{}),
		row("", "Garage", LoginChange{Password: "gp"})}, r.logins())
	var inv *InvalidRows
	if !errors.As(err, &inv) || inv.Problems[0].Row != 2 || inv.Problems[0].Field != "login" || r.file() != before {
		t.Fatalf("%v", err)
	}

	// removed and added in one save
	put(2, row("Front", "Front", LoginChange{}), row("", "Garage", LoginChange{User: "gu", Password: "gp"}))
	r.want("camera.garage.password=gp camera.garage.user=gu")
	put(1, row("Front", "Front", LoginChange{}))
	r.want("")
}

// A save of cameras.json that fails leaves the store as it was.
func TestCameraEditFailedSaveKeepsTheStore(t *testing.T) {
	r := newLoginRig(t)
	must(t, r.store.Put("camera.front.user", "fu"))
	must(t, r.store.Put("camera.front.password", "fp"))
	boom := errors.New("disk full")
	err := r.logins().editWith([]string{"Front"}, []loginCamera{{name: "Gate", origin: "Front"}}, func() error { return boom })
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	r.want("camera.front.password=fp camera.front.user=fu")
}

func TestCameraLoginStates(t *testing.T) {
	r := newLoginRig(t)
	for _, n := range []string{"camera.user", "camera.front.user", "camera.front.password", "camera.back.user", "camera.gone.password", "push.token"} {
		must(t, r.store.Put(n, "value-1"))
	}
	states, orphans, err := CameraLoginStates(r.store, []string{"Front", "Back", "Side"})
	must(t, err)
	if states["Front"] != LoginOwn || states["Back"] != LoginHalf || states["Side"] != LoginShared {
		t.Errorf("states %v", states)
	}
	if strings.Join(orphans, " ") != "camera.gone.password" {
		t.Errorf("orphans %v", orphans)
	}
}
