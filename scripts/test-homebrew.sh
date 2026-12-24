#!/usr/bin/env bash
# Validate the Homebrew formula with the archives in dist/, never touching the
# machine's own Homebrew: everything runs in a disposable copy with its own tap.
# With RAYMOND_PRIVILEGED_SMOKE=1, for disposable runners only, it uses the
# machine's Homebrew and also exercises setup and uninstall with administrator access.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
native=${RAYMOND_PRIVILEGED_SMOKE:-0}
dist=${RAYMOND_ARCHIVE_DIR:-$root/dist}
command -v brew >/dev/null || { echo 'Homebrew is required' >&2; exit 1; }
if [ "$native" = 1 ]; then
  for path in "$HOME/.raymond" /Library/LaunchDaemons/dev.raymond.plist; do
    [ ! -e "$path" ] || { echo "refusing existing $path" >&2; exit 1; }
  done
fi
# Homebrew's build sandbox may write to the system temporary directory, so its
# prefix must be elsewhere. bin/ is ignored by Git.
mkdir -p "$root/bin"
tmp=$(cd "$(mktemp -d "$root/bin/homebrew.XXXXXX")" && pwd -P)
tap=cbspire/local
cleanup() {
  if [ "$native" = 1 ]; then
    brew uninstall --force raymond >/dev/null 2>&1 || true
    brew untap "$tap" >/dev/null 2>&1 || true
  fi
  chmod -R u+w "$tmp" 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ANALYTICS=1 HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_INSTALL_CLEANUP=1
if [ "$native" != 1 ]; then
  git clone --quiet --depth 1 "file://$(brew --repository)" "$tmp/brew"
  export HOMEBREW_CACHE="$tmp/cache" HOMEBREW_LOGS="$tmp/logs" HOMEBREW_TEMP="$tmp/work" HOME="$tmp/home"
  mkdir -p "$HOME" "$HOMEBREW_TEMP"
  PATH="$tmp/brew/bin:$PATH"
  [ "$(brew --prefix)" = "$tmp/brew" ] || { echo 'Homebrew copy is not isolated' >&2; exit 1; }
fi
step() { printf '\n== %s (%ss)\n' "$*" "$SECONDS"; }
expect() { case "$(raymond version)" in "raymond $1 ("*) ;; *) echo "expected raymond $1, got $(raymond version)" >&2; exit 1;; esac; }
candidate=$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' "$dist/metadata.json")
baseline=0.1.1
curl --proto '=https' --proto-redir '=https' -fsSL "https://github.com/cbspire/raymond/releases/download/$baseline/checksums.txt" -o "$tmp/baseline.txt"

step 'create a local tap'
brew tap-new --no-git "$tap" >/dev/null
formula="$(brew --repository "$tap")/Formula/raymond.rb"
mkdir -p "$(dirname "$formula")"
"$root/packaging/homebrew/formula.sh" "$baseline" "$tmp/baseline.txt" > "$formula"

step "install the published $baseline release"
brew install --formula "$tap/raymond"
hash -r
expect "$baseline"
[ "$(command -v raymond)" = "$(brew --prefix)/bin/raymond" ]
brew audit --strict --formula "$tap/raymond"
raymond install >/dev/null
config=$(raymond config path)
echo '# owner edit' >> "$config"
before=$(shasum -a 256 "$config")

step "upgrade to $candidate"
"$root/packaging/homebrew/formula.sh" "$candidate" "$dist/checksums.txt" "file://$dist" > "$formula"
brew upgrade --formula "$tap/raymond"
expect "$candidate"
if message=$(raymond upgrade 2>&1); then echo 'raymond upgrade must leave Homebrew files alone' >&2; exit 1; fi
case "$message" in *'brew upgrade raymond'*) ;; *) echo "unclear refusal: $message" >&2; exit 1;; esac

step 'style, audit and formula test'
brew style "$tap"
brew audit --strict --formula "$tap/raymond"
brew test "$tap/raymond"

if [ "$native" = 1 ]; then
  step 'administrator setup through Homebrew'
  brewed=$(shasum -a 256 < "$(brew --prefix)/bin/raymond")
  raymond setup
  raymond status
  [ "$(shasum -a 256 < "$HOME/.raymond/bin/raymond")" = "$brewed" ]
  curl -fsS --retry 10 --retry-all-errors --retry-delay 1 http://raymond.test/ | grep -i '<title>' >/dev/null
fi

step 'reinstall'
brew reinstall --formula "$tap/raymond"
expect "$candidate"

if [ "$native" = 1 ]; then
  step 'service survives reinstall; setup is repeatable; uninstall removes it'
  raymond setup
  curl -fsS http://raymond.test/ >/dev/null
  raymond uninstall
  [ ! -e "$HOME/.raymond/bin" ] && [ ! -e "$HOME/.raymond/control.json" ]
  [ ! -e /Library/LaunchDaemons/dev.raymond.plist ] && [ ! -e /etc/resolver/raymond.test ]
fi

step 'uninstall'
brew uninstall --force --formula "$tap/raymond"
hash -r
[ ! -e "$(brew --prefix)/bin/raymond" ]
[ "$(shasum -a 256 "$config")" = "$before" ]
if [ "$native" = 1 ]; then rm -rf "$HOME/.raymond"; fi
step 'Homebrew install, upgrade, reinstall, audit, style, test and uninstall passed; configuration preserved'
