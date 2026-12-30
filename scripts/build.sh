#!/bin/sh
set -eu
version=${1:-0.2.1-dev}
case "$version" in *[!A-Za-z0-9.+-]*) echo 'Invalid version' >&2; exit 1;; esac
mkdir -p dist
sums=$(mktemp dist/.checksums.XXXXXX)
trap 'rm -f "$sums"' EXIT
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64; do
  os=${target%/*}
  arch=${target#*/}
  asset="novi-team-${os}-${arch}"
  if [ "$os" = windows ]; then asset="$asset.exe"; fi
  echo "Building $target"
  GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$asset" ./cmd/novi-team
  # Cached pre-rename installers request the old asset names from latest.
  legacy="nvi-${asset#novi-team-}"
  cp "dist/$asset" "dist/$legacy"
  digest=$(sha256sum "dist/$asset")
  printf '%s  %s\n' "${digest%% *}" "$asset" >> "$sums"
  printf '%s  %s\n' "${digest%% *}" "$legacy" >> "$sums"
done
mv "$sums" dist/SHA256SUMS
cat dist/SHA256SUMS
