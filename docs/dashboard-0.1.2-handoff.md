# 0.1.2 dashboard implementation handoff

> Historical implementation record. The work below is complete; see [validation](validation.md) for current evidence and the [changelog](../CHANGELOG.md) for what 0.1.2 contains.

## Status

Work in progress on `feat/dashboard-0.1.2`, based on published 0.1.1 (`38f1b9b`). This branch is NOT ready to merge or release. The user requested pushing this checkpoint and continuing in Codex Cloud because the local Mac must shut down. The saved cloud environment is named `raymond`; the desktop tool reported `status: ready` but `runnable: false`, preventing automatic launch.

Repository: https://github.com/cbspire/raymond. It is public. Main requires PRs and six GitHub Actions checks: `checks (macos-15)`, `checks (ubuntu-24.04)`, `smoke (macos-15)`, `smoke (ubuntu-24.04)`, `vulnerabilities`, `codeql`. Administrator enforcement, linear history and resolved conversations are required; force pushes/deletion are disabled. Zero additional reviewers are required for the sole maintainer. Preserve existing stable major Action tags. Do not redesign pipelines or bypass protection.

The user explicitly authorized implementing the complete plan below, merging through protected-main checks and publishing unprefixed tag `0.1.2` only after native macOS/Ubuntu acceptance passes. Do not install/reconfigure privileged resources on the user's workstation. Test native lifecycle only on disposable supported runners. HTTP only; HTTPS is deferred to 0.2. Keep documentation generic. Single binary, offline serving, no external runtime frontend dependencies.

## Implemented checkpoint

- `internal/control`: versioned protocol types, private Unix-socket client and proxy forwarding; separate owner/proxy credentials; browser session/CSRF/Host/Origin checks; single-use 60-second launch tokens and persistent 30-day sessions in root-owned JSON. Tests cover boundary failures, replay and session persistence. No runtime broker is wired yet.
- `internal/config/edit.go`: revision hashes, invoking-user-owned file checks, symlink rejection, atomic private writes with stale-edit detection and YAML comment preservation. Tests cover comments, stale revisions and symlinks. JSON field tags match the unchanged YAML schema.
- `internal/release`: native immutable stable-release resolution, checksum/size validation and bounded archive extraction. No downloaded shell execution. Tests reject invalid versions, duplicate checksums, traversal, duplicate/unknown members and symlinks. Not wired to upgrade yet.
- `internal/install/management.go`: initial management enrollment/resource generation, protected metadata and proxy credential, a separate root launchd/systemd management service on a private Unix socket, ownership verification and cleanup helpers. This is scaffolding: no `_manager` command, daemon server or enrollment wiring exists yet.
- Linux service templates can optionally inject the proxy credential through `LoadCredential`; the proxy retains DynamicUser and current hardening. Existing installs without management keep the old unit behavior.
- `install.SetupSource(path, executable)` extends the existing locked setup/rollback transaction to accept a verified executable. Needed for a native upgrade worker. Existing public Setup resolves os.Executable and delegates.
- Uninstall now includes management cleanup when enrolled. Needs comprehensive failure/interruption/native tests before use.

At the original checkpoint, the visual dashboard, root backend operations, safe dropped-UID helpers, CLI/dashboard integration, durable upgrade runner, logs/events and native/browser acceptance extensions are NOT implemented. No release version bump, PR, 0.1.2 tag or publication has happened.

Validation at checkpoint: package tests for config/control/release/install/Linux templates passed; full `go test ./...` run before checkpoint push. Full lint/race/integration/build matrix/Agent CI/native/browser checks remain to run after implementation. Some checkpoint tests were added alongside implementation; add behavioral tests before further DNS/proxy routing changes.

## Cloud continuation: durable operation storage

`internal/control/operations.go` adds a versioned private operation journal. It persists requests separately from API responses, serializes queued/running work with a lifetime file lock, retains bounded terminal history (128 records and 2 MiB), and validates requests both at the HTTP boundary and before enqueueing. Fixed actions reject unrelated parameters; update versions cannot contain URLs. Journals reject corrupt/unknown schemas, conflicting active records, symlinks, hard links, non-private files and incorrect ownership.

Workers must hold `Operations` open until all operation children have exited. `Start` commits running state before side effects; `Progress` and `Finish` commit before returning success. Durability failures block further writes while retaining the worker lock. A running record recovered at startup remains running and blocks new work; it cannot be started a second time. The future manager must inspect and reconcile its lifecycle/upgrade rollback journal before finishing that record. This journal does not itself launch detached workers, recover installed resources, or wire a manager backend. Those integration requirements remain mandatory, including transfer/retention of locking across executable replacement. Do not mistake journal tests for native lifecycle acceptance.

Behavioral tests cover restart persistence, serialization, interrupted-work replay prevention, transition ordering, defensive result snapshots, corrupt/private-file rejection, bounded history and write-failure lock retention. The HTTP tests also reject arbitrary actions, paths, URLs, unexpected arguments and multiple JSON values before dispatching to a backend.

Validation for this continuation: `make check`, `make integration`, `go mod tidy` (no dependency changes), installer fixtures, actionlint, govulncheck (no vulnerabilities), static Darwin/Linux amd64/arm64 builds, and tagged acceptance compilation for Darwin arm64/Linux amd64 passed. Fixed two inherited lint issues without changing config prechecks or proxy behavior. The cloud host is Debian 13; its `/tmp` belongs to an unrelated UID, so Go checks use a private workspace `TMPDIR` plus workspace Go/lint caches. Do not weaken ownership checks to accommodate the host. Native macOS 15/Ubuntu 24.04 lifecycle and browser acceptance remain unrun. The required `agent-ci` skill was absent from both the skill catalogs and filesystem; Agent CI, pushing completed changes, PR/merge and release remain outstanding. No version bump or tag was made.

## Approved product behavior

Turn `raymond.test` into Raymond's main management interface, retaining warm paper, burgundy and restrained typography. Beautiful, responsive, accessible embedded UI; no CDN dependencies.

- Services default view: register local apps by domain/backend IP/port; add/edit/remove through inline forms with field validation and clickable URLs. These are route mappings, NOT app/container process management.
- DNS/settings: zones and all currently supported config, with listeners and Docker coexistence under Advanced. Keep loopback/default-port/platform restrictions, schema version 1 and existing `routes` model. DNS records remain derived; no arbitrary DNS records or HTTPS.
- Activity: live request/service logs, pause/resume, search, host/status filters and clear empty/disconnected states. Never expose query strings, credentials, cookies or payloads. Render all logs/config as text.
- Status/version, restart, diagnostics, explicit update checks and Update Raymond. Stop requires confirmation explaining dashboard shutdown; `raymond start` brings it back.
- Browser drafts until Save & Apply. Show change summaries and warn about unsaved edits. Save validates complete config and detects external revisions. Active/saved revisions are distinct. Failed activation restores the previous working service and keeps saved edits visibly pending, with Retry/Discard.
- User corrected the initial always-available idea: dashboard lives on the existing proxy listener and disappears when Raymond stops. Restart/update briefly disconnects, then reconnects. No separate public admin port.
- Initial setup or 0.1.1 migration may require one administrator authorization. Afterwards dashboard/CLI management and software updates require NO recurring passwords. No dashboard accounts/password setup. `raymond dashboard` opens an authorized browser; setup opens it automatically where a browser exists. Token exchange must be private and never logged.

## Required architecture and continuation notes

1. Root management backend in the same executable, accessed over the private Unix socket. The Linux HTTP/DNS proxy stays restricted. The root backend remains available for CLI start/control when the proxy is stopped. Browser API traffic is forwarded by the proxy with its separate broker credential; owner-only launch endpoints cannot be accessed using that credential.
2. Fixed operations only. No API-supplied shell commands, paths, executables or download URLs. Root-owned enrollment metadata records the single authorized owner and fixed config/CLI paths. Store authorization outside editable YAML. CLI/browser must share the same operations API.
3. The management daemon and proxy use the SAME protected executable path. The manager has a separate ownership journal, credentials and persistent sessions/operations under `/var/lib/raymond/management`; these survive proxy setup's uninstall/reinstall rollback. Its launchd/systemd unit is independent of the proxy. Existing new templates deliberately allow operation children to survive manager restart (`AbandonProcessGroup`, `KillMode=process`), so durable worker/locking and orphan recovery are mandatory.
4. Implement invoking-user credential/config/CLI I/O through dropped-UID helpers. Reuse `config.OwnedDocument` and `SaveOwned`; the root broker must not blindly write into user-controlled paths. Enrollment is not yet wired to write `~/.raymond/control.json` with owner permissions. Protect file descriptors, secret contents and journals. Review symlink/ancestor/locking races and metadata validation thoroughly.
5. Wire enrollment before applying Linux proxy templates so `LoadCredential` exists. Start the manager only after the protected executable is installed. Existing enrollment must preserve owner/session/credentials; do not silently transfer management to a new account or change its managed source path. Explicit custom CLI configs need coherent ownership/error handling.
6. Durable serialized operations: queued/running/succeeded/failed with IDs and saved results; preserve rollback/progress across replacement of the manager executable. Reject conflicting concurrent operations or queue deterministically, and coordinate with the existing install lifecycle lock. Validate/recover interrupted journals at startup.
7. Native upgrade must replace the old shell-installer upgrade code, not add a root shell execution path. Fixed GitHub repo, stable immutable tag, matching native archive/checksums, strict bounds and native extraction. Update protected proxy/manager executable plus authorized owner's CLI, preserve config and browser sessions, restore previous working binaries/config on failure and confirm new version/health before success. Explicit update requests are the ONLY external network traffic.
8. Keep dashboard route precedence compatible with existing configured app routes. `raymond dashboard` must diagnose a route that shadows `raymond.test`, not silently steal that app hostname. Add strict browser API protections without exposing endpoints through app routes. Existing `internal/proxy/dashboard.go/html` are still the old landing page and should become the real UI.
9. Logs/events must be bounded, cancel subprocesses when clients disconnect, preserve log redaction and reconnect after service restarts. Use fixed log sources only. Expose diagnostics separately for config, service/resolver, listener conflicts and bounded loopback backend reachability.

## Required verification and delivery

- Security tests: missing/invalid/replayed credentials, CSRF, hostile Host/Origin, cookie ambiguity, non-owner account, config/log XSS, endpoint isolation from app routes and arbitrary operation/path/URL rejection.
- Config/operation tests: stale edits, invalid config, comment preservation, active vs saved revisions, pending retry/discard, concurrent tabs/CLI, failed activation, rollback, interrupted upgrades and journal recovery.
- Browser tests: service CRUD, DNS/Advanced editing, Save & Apply, errors/pending changes, logs/filter/pause/reconnect, restart/stop messaging and update progress; desktop/mobile keyboard/accessibility/visual verification.
- Native disposable macOS 15/arm64 and Ubuntu 24.04/amd64 tests: 0.1.1 migration, single-owner enrollment and no repeated passwords, credential delivery with restricted Linux proxy, preserved config, new management lifecycle, service/binary replacement and cleanup. Do NOT treat cross-builds as OS validation.
- `make check`, `make integration`, static Darwin/Linux amd64/arm64 matrix, vulnerability scan, actionlint and tagged acceptance compilation. Use agent-ci skill for local CI before pushing completed changes. Prior local CI runner changes go.mod/go.sum modes to 755; fix only disposable runner tracked-file modes from git ls-files metadata then retry, never weaken real checks. Use explicit ci.yml rather than --all to avoid accidentally selecting the publication workflow locally.
- Update AGENTS/plan/security docs to allow this explicitly authorized local management API (the historical plan still excludes a dashboard/control API). Update README/changelog/version metadata for 0.1.2.
- Open/update PR from this branch, fix all required checks, merge normally, then tag/push `0.1.2`. Existing Release workflow gates publication on CI/security/native checks. User dislikes duplicate entire-pipeline runs; do not redesign workflows or launch unnecessary repeated checks. Verify uploaded checksums and published binary version after success.


## Dashboard UI continuation

The embedded welcome page is replaced by a responsive management UI (`internal/proxy/dashboard.html`, `.css`, `.js`): service directory/CRUD, validation, search, draft summaries, Save & Apply, DNS/Advanced settings, pending retry/discard, activity search/host/status/pause, diagnostics/update results, and restart/stop confirmations. Keyboard dialogs, text-only rendering, bounded activity buffers, mobile layout and a strict self-only script/style CSP are included; no CDN or frontend runtime dependency is used. Launch tokens are removed from the URL fragment before exchange. Stale save errors keep the draft and its original revision.

The proxy forwards versioned management traffic through its separate credential only on the dashboard fallback host. Configured app routes retain precedence for all paths, including assets and API paths. Without enrollment, the dashboard explains disconnection and disables system actions. The root manager/enrollment/upgrade implementation is STILL missing: these UI controls are not an end-to-end native lifecycle implementation, and no native operation has been run here.

`test/browser/dashboard.cjs` tests the actual embedded assets in Chromium against a controlled API fixture and captures desktop/mobile/services/forms/settings/activity/system/error screenshots. It covers CRUD/drafts/save, CSRF delivery, duplicate domains, stale saves, text injection, filters/pause, diagnostics, stop cancellation, focus, overflow, pending and unavailable management. Run with `PLAYWRIGHT_MODULE` pointing to a Playwright package and `CHROMIUM_PATH` pointing to Chromium; set `SCREENSHOT_DIR` for screenshots. These are development-only test dependencies. Screenshots use test routes and `0.1.2-preview`, not a running privileged installation. Go tests verify asset CSP, API isolation, forwarding credential replacement and configured app precedence. Native/browser acceptance against the real manager remains outstanding.


## Dashboard feedback iteration

Workspace spacing is reduced across desktop/mobile. The header now includes a persistent dark-mode toggle; the initial preference follows the OS and is applied by a self-hosted script before painting. Live logs has its own navigation entry and console, entry count, autoscroll (only when already at the bottom), bounded buffer, filters for NDJSON and native slog/logfmt, and streaming pause/resume/disconnect handling. Chromium tests use a real continuously streaming HTTP fixture, verifying delayed entries and pause/resume as well as theme persistence and wildcard form entry. Production logs still depend on authenticated manager integration; no unauthenticated log endpoint was introduced.

Explicit `*.suffix` routes are now validated by the config package and matched consistently by the shared HTTP/DNS router. They exclude the apex, include nested descendants, and support more specific overrides. Bare suffix routes retain their existing apex/descendant behavior. Wildcard/apex ties prefer the wildcard for descendants regardless of input order. Behavioral config/router/DNS tests cover these rules and label boundaries. Screenshots have been refreshed with compact layouts, wildcard entries and dark desktop/mobile/live-log views.

## React migration

The dashboard source is now `web/src`: React/TypeScript feature components, hooks for API operations and streaming logs, shared shadcn/ui-style Radix/CVA primitives, Tailwind 4 and Lucide icons. The previous imperative HTML/JS sources have been removed. `npm run build --prefix web` generates the checked-in `internal/proxy/web` assets that Go embeds; neither Node nor a CDN is needed at runtime. The existing CI checks now rebuild the locked frontend and detect stale assets without introducing a second workflow.

Browser fixtures exercise the production React bundle, retain CRUD/drafts/wildcards/theme/logs tests and now assert no CSP violations across navigation. A fresh per-response style nonce permits Radix scroll-lock styles without enabling arbitrary inline styles or inline scripts. Go integration tests fetch the JS/CSS/theme assets through the actual proxy; native lifecycle HTTP checks recognize the React shell, with native UI acceptance still outstanding. See `web/README.md` for development/build instructions. Native manager integration remains unfinished; this migration does not add privileged operations or make the branch release-ready.


## Native manager implementation

`internal/manager` now wires the root Unix-socket daemon, OS peer UID checks, fixed native operation backend, dropped-UID owner I/O, private browser launches, bounded redacted log streaming, detached inherited-lock workers, native release upgrades and recovery. Normal-user setup enrolls/migrates once and records one owner/config/CLI; repeated setup/doctor/status/start/stop/restart/logs/upgrade uses the broker without sudo. Root-only legacy install/setup remains available without owner enrollment. Uninstall is still explicit administrator removal and cleans only matching owner credentials.

The durable install path retains a protected executable while proxy resources change, and snapshots config/binary/CLI state outside the proxy ownership journal. Enrollment is blocked from ordinary API mutations until committed. Orphaned running operations roll back or finalize a proven committed transaction; completed-record cleanup is also recovered. Helpers restore CLOEXEC before any subprocess, and service/manager contexts cancel streaming readers on shutdown. macOS service children skip acquiring the parent's lifecycle lock when recorded aliases already exist. React reconnects monitor an existing operation instead of resubmitting it.

Unit/integration tests cover ownership/CAS, private helper output, inherited locks across exec, UID/token/browser boundaries, log projection and shutdown cancellation. `scripts/smoke.sh` now also compiles/runs native manager acceptance, including actual immutable 0.1.1 migration, a sudo-denied owner phase, verified fixture updates/CLI rollback, interrupted worker reconciliation and cleanup on the supported disposable OS matrix. Do not claim those native runs passed merely because local checks or tagged compilation pass; record the actual workflow evidence before changing release readiness.


## CodeQL follow-up

Browser sessions now use an explicit `X-Raymond-Session` capability kept in tab-scoped `sessionStorage`, plus CSRF/Host/Origin checks, instead of cookies on the HTTP-only dashboard. API/log requests omit cookies and reject redirects; app routes strip reserved management headers. Reloads and native replacement preserve authorized-tab access; authorize a new tab with `raymond dashboard`. Owner helpers also validate the complete 32-bit UID/GID range and reject native all-ones identity sentinels before conversion. The runner audit is recorded in `docs/validation.md`; runner labels and workflow triggers remain unchanged.


## Automatic upgrade authorization

A successful `raymond upgrade` now uses the shared private launch-file flow to open a newly authorized dashboard after the durable update completes. No separate dashboard command is required in the normal desktop upgrade flow. The manual `raymond dashboard` command remains an optional reopening shortcut. Failed upgrades do not mint/open dashboard launches; browser-launch or shadowed-route errors do not turn a completed update into a failed update. Headless operation retains the existing nonblocking browser fallback. CLI tests exercise terminal update results, a usable browser session exchange, private launch-file permissions, browser failure and app-route precedence through the Unix broker protocol.


A native follow-up run exposed the terminal-result/worker-lock handoff race in consecutive CLI operations. New submissions now wait up to two seconds only when the durable journal has no queued/running operation and its previous holder is finishing cleanup. Active operations still conflict immediately, and request cancellation stops the wait. Regression tests retain a terminal worker lock deliberately, verify a follow-up resumes after release, and verify active-work conflicts/cancellation.
