package web

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSuccessfulSignInsAreRecordedAndListed(t *testing.T) {
	rig := newTLSRig(t, nil)
	admin := &UserAdmin{svc: newAuthService(rig.cfg.AuthDir, newFileUserStore(rig.cfg.AuthDir, time.Now), rig.auth.log, time.Now, rig.auth.hasher)}
	lastSignIn := func() *time.Time {
		t.Helper()
		list, err := admin.List() // another store over the same folder, like `holocron user list`
		if err != nil || len(list) != 1 {
			t.Fatalf("list: %v %v", list, err)
		}
		return list[0].LastSignIn
	}
	usersFile := filepath.Join(rig.cfg.AuthDir, usersFileName)
	before, err := os.ReadFile(usersFile)
	if err != nil {
		t.Fatal(err)
	}

	if rec := rig.loginFrom("192.168.1.20:1", testUser, "not the password at all"); rec.Code != 401 {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	if got := lastSignIn(); got != nil {
		t.Fatalf("a failed sign-in was recorded: %v", got)
	}
	for range 2 {
		rig.clock.advance(time.Hour)
		if rec := rig.loginFrom("192.168.1.20:2", testUser, testPassword); rec.Code != 200 {
			t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
		}
		if got := lastSignIn(); got == nil || !got.Equal(rig.clock.now()) {
			t.Fatalf("last sign-in %v, want %v", got, rig.clock.now())
		}
	}
	if after, _ := os.ReadFile(usersFile); !bytes.Equal(before, after) {
		t.Error("a sign-in rewrote users.json")
	}

	// a damaged file does not stop anyone signing in, and the next sign-in replaces it
	if err := os.WriteFile(filepath.Join(rig.cfg.AuthDir, signInsFileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := rig.loginFrom("192.168.1.20:3", testUser, testPassword); rec.Code != 200 {
		t.Fatalf("login with a damaged sign-in file: %d", rec.Code)
	}
	if got := lastSignIn(); got == nil {
		t.Error("the damaged file was not replaced")
	}
}
