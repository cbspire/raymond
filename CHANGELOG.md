# Changelog

## 0.1.2 — unreleased

### Added

- Authenticated local dashboard for routes, settings, services, diagnostics, request activity and updates, embedded in the executable.
- Native management broker: after one administrator authorization, `setup`, `start`, `stop`, `restart`, `status`, `doctor`, `logs` and `upgrade` need no further sudo.
- `main_domain` selects the dashboard hostname, for example `raymond.internal`. Omitting it keeps `raymond.test`.
- macOS setup accepts a custom DNS port such as `127.0.0.43:1053`, to coexist with CoreDNS or another DNS server. Linux setup stays on port 53.
- Homebrew formula generator and a validated local tap workflow. `raymond setup`, `upgrade` and `uninstall` respect files owned by Homebrew.
- `raymond uninstall` asks for administrator access itself.
- Setup and upgrades show their current step, and native tools print only when they fail.
- macOS service logs rotate at 10 MiB, keeping one earlier file.
- Sign out from the dashboard, and `raymond dashboard --revoke` to end every browser session.

### Security

- The root-started macOS service and foreground `sudo raymond serve` drop to `nobody` before serving.
- Remove every client-supplied forwarding header, including `Forwarded`, `X-Real-IP`, other `X-Forwarded-*` names and underscore spellings.
- Publish signed build provenance for release archives, and keep a release private until its archives are attested.
- Stopping Raymond ends every dashboard session, so a listener that takes its place cannot collect one from an open tab.
- Unauthenticated dashboard requests no longer make the privileged manager read the whole installation, and are limited in number.
- Limit concurrent browser sessions, and restrict the macOS service log to root and administrators.
- Build with Go 1.27.5, which fixes five reachable `net/http` vulnerabilities, and update vulnerable frontend build tools.

### Changed

- Preserve raw query strings byte for byte, including semicolons and invalid escapes.
- DNS returns an empty NOERROR answer for zone names and empty non-terminals, and an SOA record at the zone apex. Unknown names still return NXDOMAIN.
- Release archives are byte-identical when rebuilt from the same commit and toolchain.
- The installer works with Ubuntu's default umask, which previously made setup refuse `~/.local/bin`.
- Listener and resolver conflicts are reported before the running service is touched, and no longer prevent a failed change from being rolled back.
- The operation journal stays readable after very long errors or clock changes, which could stop the manager from starting.
- Setup checks the owner's `~/.raymond` directory before changing anything.
- Service updates continue to work after the enrolled command was deleted, for example when moving to Homebrew.
- On macOS, setup and upgrades wait for the old service to exit, which previously could make an upgrade fail and roll back.
- Update Go modules, React, Vite, TypeScript, Tailwind and release tooling, and move to the maintained `go.yaml.in/yaml/v3` module.

### Upgrade notes

- From 0.1.1, run `raymond upgrade`. It asks for administrator access once to enroll management. Existing configuration needs no edits.
- See [returning to an earlier release](docs/installation.md#return-to-an-earlier-release) for rollback.

### Known limitations

- HTTP only; HTTPS is planned for 0.2.
- Linux setup needs active systemd-networkd and systemd-resolved.
- The installer and `raymond upgrade` verify checksums, not build attestations.
- Hosted native acceptance covers macOS arm64 and Ubuntu amd64. Linux arm64 is tested in local virtual machines; macOS amd64 is cross-built and has never been run natively.

## 0.1.1 — 2026-10-30

- Add one-command installation with verified downloads, automatic configuration, administrator-assisted service setup and shell PATH setup.
- Add `raymond upgrade` (`update` alias) and version pinning.
- Add `raymond setup` for service updates with previous binary/config recovery.
- Preserve binary-only and offline archive installation.

## 0.1.0 — 2026-10-30

- Publish releases with plain semantic-version tags and support prefixed or unprefixed versions in the binary installer.
- Use stable major-version Action tags with automatic minor/patch updates.
- Use generic application examples and a `routes` configuration key, while accepting existing user files.

- Establish versioned configuration, deterministic routing and a native Go CLI.
- Add strict normalized routing, authoritative local DNS and HTTP proxying with WebSocket/streaming support.
- Add journaled ownership checks, platform service templates and explicit lifecycle commands.
- Add checksum-verifying binary installer, four-target packaging and gated CI/release workflows.
- Complete native macOS/Ubuntu lifecycle, crash recovery, offline runtime and real-package acceptance without Go on runtime PATH.
- Fix BSD wildcard-listener detection, protected executable paths, Linux scoped DNS activation and interface ownership.
- Publish downloadable candidate workflow artifacts and support pinned offline archive installation.
- Initialize and preserve `~/.raymond/raymond.yaml` automatically, including correct user ownership under sudo.
- Install reviewed user-owned executables directly into the protected service path without a manual bootstrap copy.
- Add the embedded dashboard landing page at `raymond.test`, with user-defined routes taking precedence.
- Add live service logs and HTTP access records that exclude query strings, credentials and payloads.
- Silence expected launchd service probes and acknowledge successful lifecycle commands.
- Add explicit macOS HTTP wildcard coexistence for Docker Desktop while retaining exact socket and DNS checks.
