#!/bin/sh
# Create a release installer with the two already-built Beacon binaries.
set -eu
[ "$#" -eq 1 ] || { printf '%s\n' 'Usage: package.sh DIST' >&2; exit 2; }
dist=$(CDPATH='' cd -- "$1" && pwd)
src=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
bundle=$stage/rf-link-server-native
mkdir -p "$bundle/roots" "$bundle/units"
cp "$src/install.sh" "$src/run-sas.sh" "$src/run-emqx.sh" "$src/settings.example.json" "$bundle/"
cp "$src"/units/*.service "$bundle/units/"
cp "$src"/../trust/roots/*.json "$bundle/roots/"
cp "$src/../../docs/operations/full-server-native.md" "$bundle/README.md"
cp "$dist"/rf-link-server-beacon_linux_amd64 "$dist"/rf-link-server-beacon_linux_arm64 "$dist/SHA256SUMS" "$bundle/"
(cd "$stage" && zip -qr "$stage/rf-link-server-native.zip" rf-link-server-native)
mv -f "$stage/rf-link-server-native.zip" "$dist/"
