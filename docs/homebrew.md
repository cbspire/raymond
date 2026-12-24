# Homebrew

The formula installs the same prebuilt archives as the install script: nothing is compiled, and Homebrew checks each SHA-256. No tap is published yet; use a local one to try it.

## Install from a local tap

You need release archives in `dist/`, from `make snapshot` or an extracted [candidate artifact](installation.md#install-a-candidate-without-go), and this repository.

```sh
brew tap-new --no-git cbspire/local
version=$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' dist/metadata.json)
mkdir -p "$(brew --repository cbspire/local)/Formula"
packaging/homebrew/formula.sh "$version" dist/checksums.txt "file://$PWD/dist" \
  > "$(brew --repository cbspire/local)/Formula/raymond.rb"
brew install cbspire/local/raymond
raymond setup
```

`brew install` changes nothing outside Homebrew. `raymond setup` is the separate, explicit step that asks for your password once, configures DNS, starts the service and opens the dashboard.

## Upgrade and remove

```sh
brew upgrade raymond && raymond setup        # Setup moves the service to the new release
raymond uninstall && brew uninstall raymond  # Service first, then the command
```

- `raymond upgrade` refuses to change a Homebrew copy and names these commands instead.
- `raymond setup` updates the service only to a newer **published** release, which it downloads and verifies itself. A candidate from a local tap is installed as the service only by a first setup. To replace an existing service with a candidate, run `raymond uninstall` first.
- **Update Raymond** in the dashboard updates the service but not the Homebrew command. Run `brew upgrade raymond` too.
- To remove a local tap, uninstall the formula and run `brew untap cbspire/local`.

## Who owns what

| Item | Owner | Removed by |
| --- | --- | --- |
| `$(brew --prefix)/bin/raymond` and its Cellar directory | Homebrew | `brew uninstall raymond` |
| `~/.raymond/bin/raymond`, a private copy used for administrator setup | Raymond | `raymond uninstall` |
| Protected service binary, launchd or systemd files, DNS files, `/var/lib/raymond` | Raymond | `raymond uninstall` |
| `~/.raymond/raymond.yaml` | You | You |

The private copy exists because Homebrew's Cellar is writable by every administrator account and moves with each version. Raymond refuses to run such paths with administrator access, so setup copies the command into your private directory first and applies its usual checks to that copy.

Do not use `brew services`: the formula defines no service, so the two never compete. The install script stops if Homebrew already manages `raymond`.

## Move from the install script

Install the formula, then delete the old command, usually `~/.local/bin/raymond`. The running service, its enrollment and your configuration stay as they are; updates no longer need the deleted file.

## Validate the formula

`scripts/test-homebrew.sh` installs 0.1.1, upgrades to the archives in `dist/`, reinstalls, uninstalls, and runs `brew style`, `brew audit --strict` and `brew test`. It works in a disposable copy of Homebrew, so your own installation is untouched, and downloads Homebrew's Ruby tools each time. On disposable macOS runners it also runs `raymond setup` and `raymond uninstall`.

## Publish a tap later

1. Create `cbspire/homebrew-tap` with `brew tap-new cbspire/homebrew-tap`.
2. After a release is public, download its `checksums.txt` and run `packaging/homebrew/formula.sh 0.1.2 checksums.txt > Formula/raymond.rb`. Without a third argument, URLs point to the GitHub release.
3. Run `brew audit --strict --online cbspire/tap/raymond` and `brew test cbspire/tap/raymond`, then push.

Users then run `brew install cbspire/tap/raymond`.
