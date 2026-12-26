#!/usr/bin/env bash
# Runs only inside a disposable guest started by run.sh.
set -euo pipefail
[ -d /stage/dist ] && [ "$(id -u)" = 0 ] || { echo 'disposable guest required' >&2; exit 1; }
for _ in $(seq 60); do
  state=$(systemctl is-system-running 2>/dev/null || true)
  case "$state" in running|degraded) break;; esac
  sleep 0.5
done
# Booted systemd hosts share mounts; guests do not, which hides service credentials.
mount --make-rshared /
systemctl is-active systemd-networkd systemd-resolved
export RAYMOND_PRIVILEGED_SMOKE=1 RAYMOND_TEST_USER=tester RAYMOND_ARCHIVE_DIR=/stage/dist RAYMOND_INSTALL_SCRIPT=/stage/dist/install.sh
cd /tmp
use_stub_resolver() {
  # Apple Container rewrites this file at every start.
  umount /etc/resolv.conf 2>/dev/null || true
  ln -sfn /run/systemd/resolve/stub-resolv.conf /etc/resolv.conf
}
ready() {
  for _ in $(seq 60); do
    if status=$(sudo -H -u tester /home/tester/.local/bin/raymond status 2>&1) &&
      [[ "$(getent ahostsv4 raymond.test)" = 127.0.0.42\ * ]] &&
      perl -MIO::Socket::INET -e '$s=IO::Socket::INET->new("raymond.test:80") or exit 1; print $s "GET / HTTP/1.0\r\nHost: raymond.test\r\n\r\n"; exit(<$s> !~ / 200 /)'; then
      echo "$status"
      case "$status" in *running=true*) return 0;; esac
    fi
    sleep 0.5
  done
  echo "not ready: $status" >&2
  return 1
}
case "$1" in
  lifecycle)
    /stage/acceptance.test -test.v -test.timeout=6m -test.run '^(TestInstalledLifecycle|TestOfflineRuntime)$';;
  experience)
    /stage/acceptance.test -test.v -test.timeout=6m -test.run '^TestInstallExperience$';;
  manager)
    RAYMOND_BASELINE_DIR=/stage/baseline RAYMOND_MANAGER_BINARY=/stage/candidate RAYMOND_UPDATE_BINARY=/stage/update RAYMOND_NEXT_BINARY=/stage/next \
      /stage/manager.test -test.v -test.timeout=6m -test.run '^TestNativeManagedLifecycle$';;
  restart)
    use_stub_resolver
    version=$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' /stage/dist/metadata.json)
    sudo -H -u tester env PATH="/home/tester/.local/bin:$PATH" RAYMOND_ARCHIVE_DIR=/stage/dist RAYMOND_VERSION="$version" bash /stage/dist/install.sh
    cat /proc/sys/kernel/random/boot_id > /home/tester/boot_id
    ready;;
  restarted)
    # Nothing starts Raymond here: systemd must have done it during boot.
    use_stub_resolver
    [ "$(cat /proc/sys/kernel/random/boot_id)" != "$(cat /home/tester/boot_id)" ]
    ready
    echo 'PASS: service, manager and wildcard DNS returned after a guest VM restart';;
  coredns)
    systemctl stop systemd-resolved
    RAYMOND_COREDNS=/usr/local/bin/coredns /stage/acceptance.test -test.v -test.timeout=2m -test.run '^TestCoreDNSCoexistence$';;
  unit)
    for test in /stage/unit/*.test; do echo "== $test"; "$test" -test.timeout=2m; done
    # Root skips some ownership checks; the ordinary account runs them.
    for test in /stage/unit/*.test; do echo "== tester $test"; sudo -H -u tester sh -c 'umask 022; exec "$0" -test.timeout=2m' "$test"; done
    /stage/unit/privilege.test -test.v -test.run '^TestDrop$' | tee /tmp/drop
    grep -q -- '--- PASS: TestDrop' /tmp/drop;;
  *) echo 'unknown suite' >&2; exit 1;;
esac
