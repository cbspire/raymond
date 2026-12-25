# v0.1 acceptance evidence

0.1.1 adds native setup/update checks for running-service replacement, failed-update recovery and fresh setup. Installer fixtures also cover full setup, idempotent shell PATH edits, failed setup restoration, and binary-only/offline mode.

Release `0.1.0` uses the native acceptance and publication checks described below. All product artifacts contain one native executable plus README/LICENSE. The DNS server and HTTP proxy are built into that executable.

## Native M4–M6 acceptance

[Passing native workflow run 40972916814](https://github.com/cbspire/raymond/actions/runs/40972916814) establishes the following on actual disposable OS runners:

| Capability | macOS 15 / arm64 | Ubuntu 24.04 / amd64 |
| --- | --- | --- |
| Real GoReleaser archive installed as an ordinary user | Passed | Passed |
| Go absent from runtime PATH; product built CGO_ENABLED=0 | Passed | Passed |
| No non-system runtime libraries / static Linux ELF | Passed | Passed |
| Native OS DNS and 10 routes / 50 concurrent hostnames | Passed | Passed |
| Exact backend, original Host, path, query, cookie and redirect behavior | Passed | Passed |
| localhost:80 coexistence and wildcard-listener diagnostic | Passed | Passed |
| Kernel inspection of exactly the dedicated loopback listeners | Passed | Passed |
| Actual daemon SIGKILL followed by OS service-manager recovery | Passed | Passed |
| Controlled restart and start after deleting volatile alias/link state | Passed | Passed |
| Existing-file conflicts, modified-file refusal and unrelated-file preservation | Passed | Passed |
| Owned files, aliases/interface and journal removed on uninstall | Passed | Passed |
| External networking kernel-restricted during DNS/HTTP runtime | Seatbelt policy passed | Isolated network namespace passed |

The native helper uses the platform's libc resolver, not a direct DNS query substituted for OS integration. If a disposable Ubuntu image begins with a foreign `resolv.conf`, the test first verifies that Raymond refuses to change it, then prepares the supported stub symlink as an explicit test fixture and restores the original file/symlink, mode and ownership at cleanup. The production installer never rewires `resolv.conf`. It is a compiled CI-only test binary; it is not shipped or needed by Raymond. The runtime PATH is an explicit whitelist of installer-native tools with no Go, Python, Node or external DNS/proxy program. Linux additionally verifies the daemon is non-root with only CAP_NET_BIND_SERVICE.

The cold-start test reconstructs volatile state after stopping the service and removing owned aliases/interface. It does not claim an actual machine power-cycle. HTTP protocol behavior is exercised through representative local backends; application servers and databases are supplied separately.

## Diagnostic measurements

The referenced run measured 50 native-OS-resolved concurrent requests at about 23.7 ms on macOS and 39.8 ms on Linux. Daemon RSS afterward was 26,480 KiB and 11,844 KiB respectively. These are one-run diagnostics, not a benchmark contract or throughput SLA.

## Other verification

- `make check`: format, vet, golangci-lint v2.16.0, unit tests, race detector and static binary build.
- `make integration`: ordinary high-port DNS over TCP/UDP and HTTP tests. macOS fixtures use existing localhost sockets; privileged acceptance separately validates the real dedicated aliases.
- HTTP tests cover large bodies, raw URL preservation, forwarding-header spoofing, streaming, real WebSocket frames, connection reuse and 404/502 behavior.
- Short fuzz runs completed 210,211 normalization and 134,325 suffix-boundary executions with no failures.
- Installer fixtures cover OS/architecture selection, pinned/latest versions, failed downloads, missing/ambiguous/corrupted checksums, non-regular archive members, failed executable startup, directory/symlink destinations, and offline archive mode.
- Ownership tests cover atomic publication, no-overwrite behavior, safe permissions, symlink refusal, changed-file refusal and lifecycle lock exclusion.
- `govulncheck` passes using the patched Go 1.27.5 minimum. CodeQL is conditional on repository support: private repositories opt in using `RAYMOND_CODEQL_ENABLED=true` after enabling code scanning. Otherwise its job is explicitly skipped and the summary explains the missing coverage.
- Pinned actionlint and shell syntax checks pass. Four GoReleaser archives and SHA-256 manifests are built for darwin/linux × amd64/arm64. Native acceptance covers darwin/arm64 and linux/amd64; the other two targets are cross-built.

## Local Linux guests

`test/container/run.sh` runs the Linux lifecycle, management, CoreDNS coexistence and privilege-drop suites in disposable Apple Container guests on Apple silicon. See [its guide](../test/container/README.md). Guests are Ubuntu 24.04/arm64 with a kernel rebuilt to add dummy interfaces; hosted Ubuntu amd64 and macOS arm64 jobs remain the release gate.

All six suites passed on 2026-12-25 for candidate `45de8f1` (tested as `e6c8435`, before a history rewrite that changed only author emails): packaged lifecycle and offline runtime; a full virtual machine restart after which the service, manager and DNS returned without help; the install experience; 0.1.1 migration, enrollment, dashboard sessions, native update, rollback and cleanup; CoreDNS 1.15.0 on port 53 delegating to Raymond on port 1053; and the unit suites as root and as an ordinary account. A physical machine or Mac restart has not been tested.

### Measured install and upgrade times

Candidate `45de8f1`, single runs from local archives, without download or typing a password:

| Step | Ubuntu 24.04/amd64, GitHub runner | Ubuntu 24.04/arm64, local virtual machine |
| --- | --- | --- |
| Fresh install, service running | 2.0 s | 1.3 s |
| Nothing installed to first wildcard route | 3.6 s | 2.3 s |
| Repeated install | 1.8 s | 1.5 s |
| Managed upgrade | 2.4–2.9 s | 1.4–1.6 s |
| Failed upgrade, rolled back | 4.3 s | 2.2 s |
| Uninstall | 1.1 s | 0.5 s |

Downloading, verifying and installing only the published 0.1.1 executable took 3.0–3.6 s on one macOS/arm64 workstation. The acceptance test fails above 1 minute for installation or 2 minutes to the first route. macOS timings are in the `TIMING` lines of each macOS **smoke** job.

### Homebrew

`scripts/test-homebrew.sh` passed on macOS/arm64 for the same candidate: install 0.1.1, upgrade, reinstall, uninstall, `brew style`, `brew audit --strict` and `brew test`, with the user configuration preserved. The macOS **smoke** job additionally runs `raymond setup` and `raymond uninstall` from the Homebrew copy.

Native macOS 15/arm64 and Ubuntu 24.04/amd64 results for this candidate are in the [release pull request's checks](https://github.com/cbspire/raymond/pull/10/checks). Beyond the lifecycle table above, they cover the macOS privilege drop, log permissions and rotation, a custom DNS port beside another DNS server, and waiting for launchd to finish stopping a service. Tagging runs the same jobs again on the exact release commit.

## Distribution and release checks

The **Privileged OS integration** workflow uploads candidate archives, checksums, metadata, installer and configuration/docs. Its immutable artifact names include the tested Git SHA; evidence logs are uploaded per OS. Artifacts expire after 14 days. Candidate versions are `0.1.2-rc.g<commit>`, while final tagged releases use their actual version.

Release tags use plain semantic versions, such as `0.1.0`, without a `v` prefix. Repository branch/tag protections, environment approval rules, dependency/secret scanning are settings or release-policy actions, not automatically enabled by source files. The publication job also attests every archive's build provenance; that step can only be exercised by an actual release. The release workflow requires CI, security and native OS acceptance before its publication job, followed by any approval rules configured on GitHub's `release` environment.

Linux integration currently requires already-active systemd-networkd/systemd-resolved and the resolved stub symlink. Other Linux resolver arrangements fail closed. macOS's installed daemon starts as root for its ports and aliases, then drops to `nobody`; this needs a passing native macOS run before release. No HTTPS, certificates or trust-store changes are included in v0.1.

## Local setup and dashboard changes

Native acceptance also covers initializing and preserving the ordinary user's private configuration, installing directly from the invoking user's downloaded executable, serving the embedded dashboard through native DNS, and reading HTTP access events through `raymond logs`. The historical run linked above covers the original M4–M6 baseline; the [merged feature PR checks](https://github.com/cbspire/raymond/pull/1/checks) cover these additions. Release runs validate the exact tagged commit again.

Local macOS 27/arm64 checks also verified the opt-in Docker wildcard coexistence: independent responses on separate loopback addresses with either startup order, followed by an installed daemon returning HTTP 200 at `raymond.test` while Docker/Traefik remained reachable on localhost. This is supplemental workstation evidence, not a replacement for the disposable macOS/Linux lifecycle jobs.


## 0.1.2 management acceptance

`internal/manager/native_test.go` is part of the disposable native smoke run. It must pass on actual macOS 15/arm64 and Ubuntu 24.04/amd64 runners before release. Compilation and browser fixtures are not evidence of native lifecycle success.

The new runner test downloads the immutable 0.1.1 baseline, installs/migrates it as one ordinary owner, then temporarily appends an owner-specific denial to the disposable runner's sudoers policy. The root test driver validates and restores the exact original policy. Subsequent owner setup/doctor/status/start/stop/restart/log commands must work with further elevation denied. It verifies credential delivery to the restricted proxy, browser session exchange, wildcard DNS/HTTP, config comment preservation, failed activation/pending/discard, native binary/CLI/manager replacement, rollback after owner publication, orphan-journal recovery, persistent browser sessions, hostile Origin/path/URL rejection and conservative cleanup. Updates use verified native fixture archives through a test-only transport for the fixed release URLs, without publishing a release or adding a configurable production URL.

The root test driver and versioned fixture binaries are compiled before the privileged runtime phase. Runtime PATH still excludes Go/Node and other language runtimes. Resolver/sudoers fixtures run only under the explicit disposable-runner gate and restore original files. The historical acceptance tables above continue to describe their linked historical commits.


Runner audit (2026-10-30): all four workflows use standard GitHub-hosted runners. CI and privileged OS integration select only `ubuntu-24.04` (amd64) and `macos-15` (arm64); Security and Release use `ubuntu-24.04`, and Release's reusable jobs use those same matrices. The repository is public and owned by the personal account `cbspire`. Standard runner compute is free for public repositories under [GitHub's billing rules](https://docs.github.com/en/billing/concepts/product-billing/github-actions); no larger, GPU, custom, or self-hosted runner is selected. Artifact/cache storage has separate quotas; this runner audit does not inspect account billing or storage usage.
