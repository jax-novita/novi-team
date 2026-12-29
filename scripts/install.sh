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
if [ -n "${NVI_RELEASE_URL:-}" ]; then
  base=${NVI_RELEASE_URL%/}
  case "$base" in https://*|http://127.0.0.1:*|http://localhost:*|file:///*) ;; *) echo 'Expected HTTPS, loopback or local file source' >&2; exit 1;; esac
  for item in SHA256SUMS "$asset"; do
    curl -fsSL --proto-redir '=https' "$base/$item" -o "$stage/$item"
  done
else
  # The default GitHub repository is private. Reuse gh's authenticated release downloader.
  set -- release download --repo jax-novita/nvi --dir "$stage" --pattern SHA256SUMS --pattern "$asset"
  if [ -n "${NVI_VERSION:-}" ]; then set -- "$@" "$NVI_VERSION"; fi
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
