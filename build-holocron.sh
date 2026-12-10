#!/usr/bin/env bash
# Builds holocron from this checkout and, only when asked, installs it on a Raspberry Pi over ssh.
# gofmt, vet and tests run first; a build that completes is a build that passed (unless --skip-tests).
set -euo pipefail

usage() {
	cat <<'EOF'
usage: ./build-holocron.sh [options]

With no options: gofmt, vet and tests, then holocron.exe (windows/amd64) in the repository root.

  --pull                 first fast-forward the current branch from its upstream; refuses a dirty tree
  --target OS/ARCH       build dist/holocron_OS_ARCH[.exe]; repeatable
  --all                  build every released target
  --skip-tests           skip go test (gofmt and vet still run)
  --deploy-pi [USER@HOST]
                         build linux/arm64 and install it on the Pi over ssh (host: argument or PI_HOST)
  --pi-path PATH         the binary the Pi's holocron.service runs (default .local/bin/holocron);
                         relative paths are from the remote home folder
  -h, --help             this text

Targets: windows/amd64 linux/amd64 linux/arm64 darwin/arm64 darwin/amd64
EOF
}

die() { echo "build-holocron.sh: $*" >&2; exit 1; }
bad_usage() { echo "build-holocron.sh: $*" >&2; usage >&2; exit 2; }

all_targets="windows/amd64 linux/amd64 linux/arm64 darwin/arm64 darwin/amd64"
targets=""
pull=0
skip_tests=0
deploy=0
pi_host=""
pi_path=".local/bin/holocron"
pi_path_set=0
rest=() # the arguments without --pull, for the re-run after pulling

add_target() {
	case " $all_targets " in *" $1 "*) ;; *) bad_usage "unknown target '$1'" ;; esac
	case " $targets " in *" $1 "*) ;; *) targets="$targets $1" ;; esac
}

while [ $# -gt 0 ]; do
	arg=$1
	shift
	[ "$arg" = --pull ] || rest+=("$arg")
	case $arg in
	--pull) pull=1 ;;
	--skip-tests) skip_tests=1 ;;
	--all) for t in $all_targets; do add_target "$t"; done ;;
	--target)
		[ $# -gt 0 ] || bad_usage "--target needs OS/ARCH"
		add_target "$1"
		rest+=("$1")
		shift
		;;
	--deploy-pi)
		deploy=1
		if [ $# -gt 0 ] && [ "${1#-}" = "$1" ]; then
			pi_host=$1
			rest+=("$1")
			shift
		fi
		;;
	--pi-path)
		[ $# -gt 0 ] || bad_usage "--pi-path needs a path"
		pi_path=$1
		pi_path_set=1
		rest+=("$1")
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*) bad_usage "unknown option '$arg'" ;;
	esac
done

if [ "$deploy" = 1 ]; then
	pi_host=${pi_host:-${PI_HOST:-}}
	[ -n "$pi_host" ] || bad_usage "--deploy-pi needs USER@HOST (or set PI_HOST)"
	case $pi_host in -* | *[!A-Za-z0-9._@-]*) bad_usage "not a USER@HOST or ssh alias: '$pi_host'" ;; esac
	pi_path=${pi_path#\~/}
	case $pi_path in "" | -* | */ | *[!A-Za-z0-9._/-]*) bad_usage "--pi-path may hold only letters, digits, . _ - and /" ;; esac
elif [ "$pi_path_set" = 1 ]; then
	bad_usage "--pi-path only applies with --deploy-pi"
fi

cd "$(dirname "$0")"

if [ "$pull" = 1 ]; then
	[ -z "$(git status --porcelain)" ] || die "--pull refused: the working tree has changes; commit or remove them first"
	git pull --ff-only
	# run the script as pulled, not the one bash is still reading
	exec bash "./$(basename "$0")" ${rest[@]+"${rest[@]}"}
fi

export PATH="$HOME/.local/go/bin:$PATH"
command -v go >/dev/null || die "go not found: install Go $(awk '/^go /{print $2}' go.mod) (macOS: brew install go; Linux: https://go.dev/dl/)"
if [ "$deploy" = 1 ]; then
	for tool in ssh scp; do
		command -v "$tool" >/dev/null || die "--deploy-pi needs ssh and scp"
	done
fi

unformatted="$(gofmt -l cmd internal)"
[ -z "$unformatted" ] || {
	echo "$unformatted"
	die "gofmt: files above need formatting"
}
go vet ./...
if [ "$skip_tests" = 1 ]; then
	echo "tests skipped (--skip-tests)"
else
	go test -p 1 ./... # one package at a time: the web and real-process suites are heavy
fi
version="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
ldflags="-X main.version=$version -X holocron/internal/web.version=$version"

build() { # os arch output
	CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -ldflags "$ldflags" -o "$3" ./cmd/holocron
	echo "built $(pwd)/$3 ($version)"
}

# no target and no deploy: the Windows executable in the repository root
if [ -z "$targets" ] && [ "$deploy" = 0 ]; then
	build windows amd64 holocron.exe
	exit 0
fi
[ "$deploy" = 0 ] || add_target linux/arm64
mkdir -p dist
for t in $targets; do
	os=${t%/*}
	arch=${t#*/}
	ext=""
	[ "$os" != windows ] || ext=.exe
	build "$os" "$arch" "dist/holocron_${os}_${arch}${ext}"
done
[ "$deploy" = 1 ] || exit 0

echo "copying to $pi_host:$pi_path.new"
scp dist/holocron_linux_arm64 "$pi_host:$pi_path.new" ||
	die "copy to $pi_host failed; the service on the Pi was not touched"

# Runs on the Pi, as the ssh user (the owner of the user service). No sudo.
ssh "$pi_host" bash -s -- "$pi_path" "$pi_host" <<'REMOTE'
set -u
path=$1
host=$2
unit=holocron.service
case $path in /*) bin=$path ;; *) bin=$HOME/$path ;; esac
new=$bin.new
prev=$bin.prev
# a non-interactive ssh session may lack it; systemctl --user needs it
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"

untouched() {
	echo "deploy failed: $1" >&2
	echo "The installed program and the service were not changed." >&2
	rm -f "$new"
	exit 1
}
failed() {
	echo "deploy failed: $1" >&2
	if [ -f "$prev" ]; then
		echo "Roll back with:" >&2
		echo "  ssh $host 'export XDG_RUNTIME_DIR=/run/user/\$(id -u); systemctl --user stop $unit && cp -p $prev $bin && systemctl --user start $unit'" >&2
	else
		echo "There is no $prev to roll back to." >&2
	fi
	exit 1
}

systemctl --user cat "$unit" </dev/null >/dev/null ||
	untouched "cannot read $unit with systemctl --user (is it installed for this user? if nobody is logged in on the Pi, run once there: loginctl enable-linger $(id -un))"
case $(systemctl --user show -p ExecStart --value "$unit" </dev/null) in
*"path=$bin ;"*) ;;
*) untouched "$unit does not run $bin; pass --pi-path with the path from: systemctl --user cat $unit" ;;
esac
chmod 755 "$new" || untouched "cannot make $new executable"
"$new" version </dev/null || untouched "the new binary does not run on this machine"

was_active=0
systemctl --user is-active --quiet "$unit" </dev/null && was_active=1
echo "stopping $unit"
systemctl --user stop "$unit" </dev/null || failed "cannot stop $unit (check: systemctl --user status $unit)"

restart_old() {
	if [ "$was_active" = 1 ]; then
		systemctl --user start "$unit" </dev/null || echo "and the old program did not start: systemctl --user status $unit" >&2
	fi
	untouched "$1"
}
# keep the rollback copy of a program that worked: not one that was not running, and not the same bytes
if [ ! -f "$bin" ]; then
	echo "no earlier program at $bin"
elif cmp -s "$bin" "$new" || { [ "$was_active" = 0 ] && [ -f "$prev" ]; }; then
	echo "keeping the existing rollback copy (the installed program is unchanged or was not running)"
else
	cp -p "$bin" "$prev" || restart_old "cannot save the rollback copy $prev"
fi
mv -f "$new" "$bin" || restart_old "cannot install $bin"

"$bin" version </dev/null || failed "$bin version failed; the service is stopped"
if report=$("$bin" doctor </dev/null 2>&1); then
	echo "$report"
else
	echo "$report"
	echo "WARNING: holocron doctor reports failures:" >&2
	echo "$report" | grep '^fail ' >&2
fi
echo "starting $unit"
systemctl --user start "$unit" </dev/null || failed "cannot start $unit"

# status exits 1 until the supervisor has written its first heartbeat
tries=0
until status=$("$bin" status </dev/null 2>&1); do
	tries=$((tries + 1))
	if [ "$tries" -ge 15 ]; then
		echo "$status"
		failed "holocron status still reports not running"
	fi
	sleep 2
done
echo "$status"
systemctl --user is-active --quiet "$unit" </dev/null || failed "$unit is not active"
echo "deployed to $host:$bin"
REMOTE
