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
case "$1" in
  lifecycle)
    /stage/acceptance.test -test.v -test.timeout=6m -test.run '^(TestInstalledLifecycle|TestOfflineRuntime)$';;
  experience)
    /stage/acceptance.test -test.v -test.timeout=6m -test.run '^TestInstallExperience$';;
  manager)
    RAYMOND_BASELINE_DIR=/stage/baseline RAYMOND_MANAGER_BINARY=/stage/candidate RAYMOND_UPDATE_BINARY=/stage/update RAYMOND_NEXT_BINARY=/stage/next \
      /stage/manager.test -test.v -test.timeout=6m -test.run '^TestNativeManagedLifecycle$';;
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
