#!/bin/sh
set -eu
umask 077
case "$(uname -s)" in
  Darwin) os=darwin;; Linux) os=linux;; MINGW*|MSYS*) os=windows;;
  *) echo 'Unsupported OS' >&2; exit 1;;
esac
case "$(uname -m)" in
  aarch64|arm64) arch=arm64;; x86_64|amd64) arch=amd64;;
  *) echo 'Unsupported architecture' >&2; exit 1;;
esac
bin=nvi
if [ "$os" = windows ]; then bin=nvi.exe; fi
asset="nvi-$os-$arch${bin#nvi}"
dest=${NVI_INSTALL_DIR:-"$HOME/.local/bin"}
mkdir -p "$dest"
stage=$(mktemp -d "$dest/.nvi-install.XXXXXXXX")
trap 'rm -f "$stage/$asset" "$stage/SHA256SUMS"; rmdir "$stage"' EXIT
base=${NVI_RELEASE_URL:-}
version=${NVI_VERSION:-}
if [ -z "$base" ]; then
  case "$version" in -*|*[!A-Za-z0-9.+_-]*) echo 'Invalid release tag' >&2; exit 1;; esac
  if ! command -v gh >/dev/null 2>&1 || ! gh auth status --hostname github.com >/dev/null 2>&1; then
    base=https://github.com/jax-novita/nvi/releases/latest/download
    if [ -n "$version" ]; then base="https://github.com/jax-novita/nvi/releases/download/$version"; fi
  fi
fi
if [ -n "$base" ]; then
  base=${base%/}
  case "$base" in
    https://*|file:///*) ;;
    http://127.0.0.1:*|http://localhost:*)
      port=${base#http://*:}
      case "${port%%/*}" in ''|*[!0-9]*) echo 'Invalid loopback port' >&2; exit 1;; esac ;;
    *) echo 'Expected HTTPS, loopback or local file source' >&2; exit 1;;
  esac
  for item in SHA256SUMS "$asset"; do
    if ! curl -fsSL --proto-redir '=https' "$base/$item" -o "$stage/$item"; then
      echo 'Download failed. Check the public release URL or use authenticated gh for a private release.' >&2
      exit 1
    fi
  done
else
  set -- release download --repo jax-novita/nvi --dir "$stage" --pattern SHA256SUMS --pattern "$asset"
  if [ -n "$version" ]; then set -- "$@" "$version"; fi
  gh "$@"
fi
expected=$(awk -v name="$asset" 'NF==2 && ($2==name || $2=="*"name) {print $1}' "$stage/SHA256SUMS")
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum < "$stage/$asset" | awk '{print $1}')
else
  actual=$(shasum -a 256 < "$stage/$asset" | awk '{print $1}')
fi
if [ "${#actual}" != 64 ] || [ "$actual" != "$expected" ]; then echo 'nvi SHA-256 mismatch' >&2; exit 1; fi
chmod 755 "$stage/$asset"
if [ -d "$dest/$bin" ]; then echo 'Install path is a directory' >&2; exit 1; fi
mv -f "$stage/$asset" "$dest/$bin"
"$dest/$bin" --version
echo "Installed in $dest. Add it to PATH if necessary."
