#!/bin/sh
set -eu
state=/var/lib/rf-link-server
marker=$state/broker-marker/boot
rm -f "$marker"
until [ -s "$state/dashboard/password" ]; do sleep 1; done
random_hex() { od -An -v "-N$1" -tx1 /dev/urandom | tr -d ' \n'; }
boot=$(random_hex 16)
[ "${#boot}" -eq 32 ] || exit 1
password=$(cat "$state/dashboard/password")
case "$password" in ''|*[!0-9a-f]*) exit 1;; esac
[ "${#password}" -eq 48 ] || exit 1

# Keep the cookie in the broker's private data directory across restarts.
if [ ! -s "$state/emqx/beacon-cookie" ]; then
  cookie=$(random_hex 32)
  [ "${#cookie}" -eq 64 ] || exit 1
  printf '%s\n' "$cookie" > "$state/emqx/beacon-cookie.new"
  mv -f "$state/emqx/beacon-cookie.new" "$state/emqx/beacon-cookie"
fi
export EMQX_NODE__COOKIE=$(cat "$state/emqx/beacon-cookie")
export EMQX_DASHBOARD__DEFAULT_PASSWORD="\"$password\""
export EMQX_AUTHENTICATION__1='{mechanism = password_based, backend = http, enable = true, method = post, url = "http://127.0.0.1:8081/auth/'"$boot"'", headers = {"Content-Type" = "application/json"}, body = {username = "${username}", password = "${password}"}}'
printf '%s\n' "$boot" > "$marker.new"
mv -f "$marker.new" "$marker"
exec ./bin/emqx foreground
