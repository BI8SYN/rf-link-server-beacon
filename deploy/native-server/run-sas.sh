#!/bin/bash
set -euo pipefail
state=/var/lib/rf-link-server
marker=$state/sas-marker/loaded
config=$state/sas/managed.json
exchange=$state/exchange/sas.json
pid=
cleanup() {
  rm -f "$marker" "$marker.new"
  if [[ -n "$pid" ]]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" || true
  fi
}
trap cleanup EXIT
trap 'exit 0' TERM INT
rm -f "$marker" "$marker.new"
until [[ -s "$exchange" ]]; do sleep 1; done
mkdir -p "$state/sas/roots"
# SAS writes its role and CRL state alongside the roots directory.
for root in /opt/rf-link-server/roots/*.json; do
  install -m 0644 "$root" "$state/sas/roots/"
done
cp -- "$exchange" "$config"
hash=$(sha256sum "$config")
hash=${hash%% *}
# The application uses HOME for SAS state and /opt/.../sas for builtin roles.
./sas --config "$config" &
pid=$!
for ((attempt = 0; attempt < 45; attempt++)); do
  kill -0 "$pid"
  if (: > /dev/tcp/127.0.0.1/8080) 2>/dev/null; then
    printf '%s\n' "$hash" > "$marker.new"
    mv -f "$marker.new" "$marker"
    while kill -0 "$pid" 2>/dev/null && cmp -s "$exchange" "$config"; do sleep 1; done
    # A config change or crash must start a fresh SAS process.
    exit 1
  fi
  sleep 1
done
printf '%s\n' 'SAS did not start its loopback listener.' >&2
exit 1
