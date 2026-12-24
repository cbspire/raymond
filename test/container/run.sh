#!/usr/bin/env bash
# Run Linux acceptance inside disposable Apple Container guests. Nothing on the
# host is modified: no DNS, resolver, service or privileged change. Guests share
# one read-only staging directory and an internal network without egress.
#
#   test/container/run.sh image    build the guest image and kernel with Docker
#   test/container/run.sh          build candidates and run every suite
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
cache=${RAYMOND_GUEST_CACHE:-$root/bin/guest}
image=raymond-systemd-test:local
kernel_version=6.18.56
kernel_sha256=4633bbda2ab95eaf2a7af4041236451d6759c72e6946265531af4b3aacefbf89
suites=(lifecycle restart experience manager coredns unit)
fail() { printf 'container tests: %s\n' "$*" >&2; exit 1; }
command -v container >/dev/null || fail 'Apple Container is required'
[ "$(uname -m)" = arm64 ] || fail 'Apple Container guests require Apple silicon'

if [ "${1:-}" = image ]; then
  mkdir -p "$cache"
  docker build -f "$root/test/container/Containerfile" -t "$image" "$root/test/container"
  docker save "$image" -o "$cache/image.tar"
  container image load -i "$cache/image.tar"
  rm "$cache/image.tar"
  context=$(mktemp -d)
  trap 'rm -rf "$context"' EXIT
  container run --rm "$image" zcat /proc/config.gz > "$context/guest.config"
  docker build -f "$root/test/container/Containerfile.kernel" --build-arg "KERNEL_VERSION=$kernel_version" \
    --build-arg "KERNEL_SHA256=$kernel_sha256" --output "$cache" "$context"
  exit 0
fi
[ "$#" -eq 0 ] || fail 'usage: run.sh [image]'
[ -f "$cache/Image" ] || fail 'run test/container/run.sh image first'

stage=$(mktemp -d)
id="raymond-test-$$"
cleanup() {
  for suite in "${suites[@]}"; do container stop "$id-$suite" >/dev/null 2>&1 || true; done
  container delete "$id-restart" >/dev/null 2>&1 || true
  container network delete "$id" >/dev/null 2>&1 || true
  rm -rf "$stage"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

cd "$root"
if ! command -v goreleaser >/dev/null; then goreleaser() { go run github.com/goreleaser/goreleaser/v2@v2.20.7 "$@"; }; fi
goreleaser release --snapshot --clean >"$stage/goreleaser.log" 2>&1 || { cat "$stage/goreleaser.log" >&2; exit 1; }
mkdir -p "$stage/dist" "$stage/baseline" "$stage/unit"
cp dist/*.tar.gz dist/checksums.txt dist/metadata.json scripts/install.sh "$stage/dist/"
# Migration starts from the published 0.1.1 release; guests cannot download it.
for file in checksums.txt raymond_0.1.1_linux_arm64.tar.gz; do
  curl --proto '=https' --proto-redir '=https' -fsSL "https://github.com/cbspire/raymond/releases/download/0.1.1/$file" -o "$stage/baseline/$file"
done
export CGO_ENABLED=0 GOOS=linux GOARCH=arm64
go build -trimpath -o "$stage/candidate" ./cmd/raymond
go build -trimpath -ldflags='-X main.version=0.1.2' -o "$stage/update" ./cmd/raymond
go build -trimpath -ldflags='-X main.version=0.1.3' -o "$stage/next" ./cmd/raymond
go test -c -tags osintegration -o "$stage/acceptance.test" ./test/acceptance
go test -c -tags osintegration -o "$stage/manager.test" ./internal/manager
for package in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./cmd/... ./internal/... ./test/integration); do
  go test -c -o "$stage/unit/$(basename "$package").test" "$package"
done
unset CGO_ENABLED GOOS GOARCH
cp test/container/guest.sh "$stage/guest.sh"

container network create --internal "$id" >/dev/null
for suite in "${suites[@]}"; do
  (
    # A guest that restarts must outlive its first stop; cleanup deletes it.
    remove=--rm
    [ "$suite" != restart ] || remove=--label=raymond-test
    container run -d "$remove" --name "$id-$suite" --cap-add ALL --cpus 2 --memory 1g --kernel "$cache/Image" \
      --network "$id" --mount "type=bind,source=$stage,target=/stage,readonly" "$image" >/dev/null
    container exec "$id-$suite" bash /stage/guest.sh "$suite"
    if [ "$suite" = restart ]; then
      container stop "$id-$suite"
      container start "$id-$suite"
      container exec "$id-$suite" bash /stage/guest.sh restarted
    fi
  ) >"$stage/$suite.log" 2>&1 &
  pids+=("$!")
done
status=0
for i in "${!suites[@]}"; do
  if wait "${pids[$i]}"; then result=PASS; else result=FAIL; status=1; fi
  printf '%s %s\n' "$result" "${suites[$i]}"
  [ "$result" = PASS ] || tail -n 80 "$stage/${suites[$i]}.log"
  grep -h "TIMING" "$stage/${suites[$i]}.log" || true
done
mkdir -p "$cache/logs"
for suite in "${suites[@]}"; do cp "$stage/$suite.log" "$cache/logs/"; done
printf 'Logs: %s\n' "$cache/logs"
exit "$status"
