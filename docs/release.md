# Releasing

> **Pushing a tag such as `0.1.2` publishes automatically.** The `release` and `platform-validation` environments have no protection rules, so nothing asks for approval once the checks pass. Add required reviewers to the `release` environment in the repository settings if you want a final confirmation.

## Checklist

1. All checks pass on the pull request's latest commit, including both **smoke** jobs.
2. `CHANGELOG.md` has the release date instead of "unreleased", and `docs/release-notes/<version>.md` is final. The release fails before publishing anything if that file is missing.
3. Merge to `main`, and wait for the checks on the merge commit. Tag soon after: the README on `main` already describes the new release, while the installer still downloads the previous one.
4. Create and push a plain version tag, without `v`: `git tag 0.1.2 && git push origin 0.1.2`.
5. The workflow repeats CI, security and native acceptance on the tagged commit, builds a **draft** release, attests every archive, and only then makes it public. If a step fails, the draft stays private: delete it and the tag before trying again.
6. Verify the public release:

   ```sh
   gh release download 0.1.2 --repo cbspire/raymond --dir raymond-0.1.2
   cd raymond-0.1.2
   shasum -a 256 -c checksums.txt
   gh attestation verify raymond_0.1.2_darwin_arm64.tar.gz --repo cbspire/raymond \
     --signer-workflow cbspire/raymond/.github/workflows/release.yml
   ```

   `raymond version` must print the tagged version and commit.
7. Run the one-line installer on a clean machine, and `raymond upgrade` on one that has the previous release. Until 0.1.2 is public, this download path can only be tested with 0.1.1.
8. Optionally [publish the Homebrew tap](homebrew.md#publish-a-tap-later).

Published archives are immutable. If a release is bad, publish a higher version: installed managers only move forward. Users can [return to an earlier release](installation.md#return-to-an-earlier-release) by hand.

## What is verified, and by whom

| Check | Published | Enforced by the installer and `raymond upgrade` | Enforced by Homebrew |
| --- | --- | --- | --- |
| HTTPS from the fixed repository | Yes | Yes | Yes |
| SHA-256 of the archive | `checksums.txt` | Yes, from the same release | Yes, from the formula |
| Exact archive members and version | | Yes | Formula test |
| Signed build provenance | GitHub attestation | **No**, verify it yourself | **No** |

## Supported platforms

| Platform | Evidence |
| --- | --- |
| macOS 15, Apple silicon | Native acceptance on GitHub runners for every change |
| Ubuntu 24.04, amd64 | Native acceptance on GitHub runners for every change |
| Ubuntu 24.04, arm64 | Native acceptance in local virtual machines, including a restart |
| macOS, Intel | Cross-built only; **never run natively** |
| Other systemd distributions | Untested; need active systemd-networkd and systemd-resolved |
