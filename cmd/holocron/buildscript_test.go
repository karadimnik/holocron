package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// build-holocron.sh against fake go, gofmt, ssh, scp and systemctl: nothing is compiled and nothing
// leaves this machine. The fake ssh runs the remote part here, with a temporary folder as the Pi's home.

type buildScript struct {
	t                 *testing.T
	repo, bin, remote string
	log               string
	env               []string
}

func newBuildScript(t *testing.T) *buildScript {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}
	dir := t.TempDir()
	s := &buildScript{t: t, repo: filepath.Join(dir, "repo"), bin: filepath.Join(dir, "bin"),
		remote: filepath.Join(dir, "pi"), log: filepath.Join(dir, "calls")}
	script, err := os.ReadFile(filepath.Join("..", "..", "build-holocron.sh"))
	if err != nil {
		t.Fatal(err)
	}
	s.write(filepath.Join(s.repo, "build-holocron.sh"), string(script))
	s.write(filepath.Join(s.bin, "gofmt"), "")
	// the "built" program is itself a script that answers version, doctor and status
	s.write(filepath.Join(s.bin, "go"), `echo "go $1 ${GOOS:-}/${GOARCH:-}" >>"$CALLS"
[ "$1" = build ] || exit 0
while [ "$1" != -o ]; do shift; done
printf '#!/bin/sh\necho "holocron $1 new"\n[ "$1" != "$FAIL_STEP" ] || { echo "fail relay down"; exit 1; }\n' >"$2"
chmod 755 "$2"
`)
	s.write(filepath.Join(s.bin, "scp"), `echo "scp $*" >>"$CALLS"
cp "$1" "$PI/${2#*:}"
`)
	s.write(filepath.Join(s.bin, "ssh"), `echo "ssh $1" >>"$CALLS"
shift
HOME="$PI" exec "$@"
`)
	s.write(filepath.Join(s.bin, "systemctl"), `echo "systemctl $2" >>"$CALLS"
[ "$2" != show ] || echo "{ path=$PI/.local/bin/holocron ; argv[]=x ; }"
`)
	s.write(filepath.Join(s.bin, "sleep"), "")
	s.write(filepath.Join(s.remote, ".local", "bin", "holocron"), "echo old\n")
	s.env = []string{"PATH=" + s.bin + ":/usr/bin:/bin", "HOME=" + dir, "PI=" + s.remote, "CALLS=" + s.log}
	return s
}

func (s *buildScript) write(path, body string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/usr/bin/env bash\n"+body), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

// run returns the output, the logged calls and the exit code.
func (s *buildScript) run(env []string, args ...string) (string, string, int) {
	s.t.Helper()
	_ = os.Remove(s.log)
	cmd := exec.Command("bash", append([]string{filepath.Join(s.repo, "build-holocron.sh")}, args...)...)
	cmd.Env = append(append([]string{}, s.env...), env...)
	out, err := cmd.CombinedOutput()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		s.t.Fatal(err)
	}
	calls, _ := os.ReadFile(s.log)
	return string(out), string(calls), cmd.ProcessState.ExitCode()
}

func TestBuildScriptArguments(t *testing.T) {
	s := newBuildScript(t)
	for _, args := range [][]string{
		{"--nope"}, {"--target"}, {"--target", "plan9/arm"}, {"--deploy-pi"}, {"--deploy-pi", "bad host"},
		{"--pi-path", "x"}, {"--deploy-pi", "u@192.168.1.50", "--pi-path", "a;b"},
	} {
		if out, calls, code := s.run(nil, args...); code != 2 || calls != "" {
			t.Errorf("%q: code %d, calls %q, output %s", args, code, calls, out)
		}
	}
	// PI_HOST alone must not deploy
	out, calls, code := s.run([]string{"PI_HOST=u@192.168.1.50"})
	if code != 0 || calls != "go vet /\ngo test /\ngo build windows/amd64\n" {
		t.Errorf("no flags: code %d, calls %q, output %s", code, calls, out)
	}
	out, calls, code = s.run(nil, "--skip-tests", "--all")
	want := "go vet /\ngo build windows/amd64\ngo build linux/amd64\ngo build linux/arm64\ngo build darwin/arm64\ngo build darwin/amd64\n"
	if code != 0 || calls != want {
		t.Errorf("--all: code %d, calls %q, output %s", code, calls, out)
	}
	if _, err := os.Stat(filepath.Join(s.repo, "dist", "holocron_windows_amd64.exe")); err != nil {
		t.Error(err)
	}
}

func TestBuildScriptDeployPi(t *testing.T) {
	for _, c := range []struct {
		name, failStep string
		code           int
		want           []string
	}{
		{"ok", "", 0, []string{"holocron status new", "deployed to"}},
		{"doctor fails", "doctor", 0, []string{"WARNING: holocron doctor", "fail relay down", "deployed to"}},
		{"status fails", "status", 1, []string{"deploy failed: holocron status", "Roll back with:", "holocron.prev"}},
		{"new binary does not run", "version", 1, []string{"does not run on this machine", "were not changed"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newBuildScript(t)
			out, calls, code := s.run([]string{"PI_HOST=u@192.168.1.50", "FAIL_STEP=" + c.failStep}, "--skip-tests", "--deploy-pi")
			if code != c.code {
				t.Fatalf("code %d, want %d\n%s", code, c.code, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q\n%s", w, out)
				}
			}
			dir := filepath.Join(s.remote, ".local", "bin")
			installed, _ := os.ReadFile(filepath.Join(dir, "holocron"))
			prev, _ := os.ReadFile(filepath.Join(dir, "holocron.prev"))
			if c.failStep == "version" {
				if strings.Contains(calls, "systemctl stop") || !strings.Contains(string(installed), "echo old") {
					t.Errorf("the old install was touched: %q", calls)
				}
				return
			}
			if !strings.Contains(string(prev), "echo old") || strings.Contains(string(installed), "echo old") {
				t.Errorf("installed %q, prev %q", installed, prev)
			}
			if !strings.Contains(calls, "systemctl stop\nsystemctl start\n") {
				t.Errorf("calls %q", calls)
			}
		})
	}
}
