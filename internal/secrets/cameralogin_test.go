package secrets

import (
	"strings"
	"testing"
)

func TestCameraLoginNames(t *testing.T) {
	user, pass := CameraLoginNames(strings.Repeat("a", MaxCameraKeyLen))
	if !ValidName(user) || !ValidName(pass) || len(pass) != MaxNameLen {
		t.Errorf("%q %q", user, pass)
	}
	for _, n := range []string{CameraUserName, CameraPasswordName, "camera.front.user", "camera.id-0a1b.password"} {
		if !IsCameraLoginName(n) {
			t.Errorf("%q is a camera login name", n)
		}
	}
	for _, n := range []string{"push.token", "camera.front", "camera..user", "camera.front.token", "cameras.front.user"} {
		if IsCameraLoginName(n) {
			t.Errorf("%q is not a camera login name", n)
		}
	}
}

// The env backend reads a camera's own login from HOLOCRON_SECRET_CAMERA_<KEY>_USER and _PASSWORD
// and lists it under the dotted names.
func TestEnvBackendCameraOwnLogin(t *testing.T) {
	p := newEnv(envOf("HOLOCRON_SECRET_CAMERA_FRONT_USER=u1", "HOLOCRON_SECRET_CAMERA_FRONT_PASSWORD=p1",
		"HOLOCRON_SECRET_CAMERA_ID_0A1B_PASSWORD=p2", "HOLOCRON_SECRET_PUSH_TOKEN=t"))
	names, err := p.List()
	if err != nil || strings.Join(names, " ") != "camera.front.password camera.front.user camera.id-0a1b.password push_token" {
		t.Fatalf("%v %v", names, err)
	}
	for _, n := range names[:3] {
		if _, err := p.Get(n); err != nil {
			t.Errorf("Get(%q): %v", n, err)
		}
	}
}
