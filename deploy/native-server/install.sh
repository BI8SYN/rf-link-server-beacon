#!/bin/sh
set -eu
umask 077

die() { printf '%s\n' "$*" >&2; exit 1; }
[ "$#" -eq 1 ] || die "用法：sudo ./install.sh settings.json"
[ "$(id -u)" = 0 ] || die "请以 root 运行安装器。"
[ "$(uname -s)" = Linux ] && [ -d /run/systemd/system ] || die "需要运行 systemd 的 Linux。"
[ "$(sed -n 's/^ID=//p' /etc/os-release | tr -d '"')" = ubuntu ] &&
  [ "$(sed -n 's/^VERSION_ID=//p' /etc/os-release | tr -d '"')" = 24.04 ] || die "需要 Ubuntu 24.04 LTS。"

case "$(uname -m)" in
  x86_64)
    arch=amd64
    sas_arch=x64
    emqx_hash=af2fd70c65a9a2e379cb32a71603872d16604744741d2d28b93941d2917b3811
    sas_hash=c5886d5b60394dbc55513b1b61d0cc2047ae6a44e35106e16cc80d173ea895f2 ;;
  aarch64)
    arch=arm64
    sas_arch=arm64
    emqx_hash=46f3e850dbb3f98b982a24a4edccc39a78e0228640a909ed3b3f9ee3d4ab10e3
    sas_hash=359a5d21ea8dc2dbba26cabe72921414c9ec9f9534ed6537263e173cfecdd435 ;;
  *) die "需要 amd64 或 arm64。" ;;
esac

source_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
prefix=/opt/rf-link-server
state=/var/lib/rf-link-server
conf=/etc/rf-link-server
unit_dir=/etc/systemd/system
services='rf-link-native-beacon rf-link-native-sas rf-link-native-emqx'
accounts='rf-link-native-beacon rf-link-native-sas rf-link-native-emqx'

exec 9>/run/lock/rf-link-native-install.lock
flock -n 9 || die "已有一个原生安装进程正在运行。"
stage=$(mktemp -d /opt/.rf-link-native.XXXXXXXX)
trap 'rm -rf -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM
binary=rf-link-server-beacon_linux_$arch
cp -- "$1" "$stage/settings.json"
install -m 0755 "$source_dir/$binary" "$stage/beacon"
expected=$(awk -v name="$binary" '$2 == name && NF == 2 { n++; hash=$1 } END { if (n == 1) print hash; else exit 1 }' "$source_dir/SHA256SUMS")
verify() {
  printf '%s  %s\n' "$1" "$2" | sha256sum --check --status - || die "SHA-256 校验失败：${2##*/}"
}
verify "$expected" "$stage/beacon"
port=$("$stage/beacon" native-stack validate "$stage/settings.json")

check_port() {
  listeners=$(ss -H -ltn "sport = :$1")
  [ -z "$listeners" ] || die "TCP 端口 $1 已占用。"
}
unmanaged_path() {
  [ ! -e "$1" ] && [ ! -L "$1" ] || die "已有以下路径，无法接管：$1"
}
if [ -d "$prefix" ] && [ ! -L "$prefix" ] && [ -f "$prefix/.installed" ]; then
  cmp -s "$stage/beacon" "$prefix/beacon" || die "请使用最初安装的同版发行包重试或修改配置。"
  if [ -f "$conf/settings.json" ]; then
    old_port=$("$stage/beacon" native-stack validate "$conf/settings.json")
    if [ "$port" != "$old_port" ]; then check_port "$port"; fi
  fi
else
  unmanaged_path "$prefix"
  unmanaged_path "$state"
  unmanaged_path "$conf"
  for account in $accounts; do
    if getent passwd "$account" >/dev/null || getent group "$account" >/dev/null; then
      die "已有系统账号或组：$account"
    fi
  done
  for unit in $services emqx fmo-sas rf-link-server-beacon; do
    load_state=$(systemctl show --property=LoadState --value "$unit.service")
    [ "$load_state" = "not-found" ] || die "检测到已有服务：$unit.service"
  done
  for port_to_check in "$port" 4370 5370 8080 8081 11883 18083; do
    check_port "$port_to_check"
  done

  printf '%s\n' "安装系统依赖并下载 EMQX 5.8.9、FMO SAS 1.3.0。"
  missing=
  for package in ca-certificates curl libatomic1 libicu74 libkrb5-3 libncurses6 libsasl2-2 libssl3t64 libstdc++6 zlib1g; do
    if [ "$(dpkg-query -W -f '${db:Status-Status}' "$package" 2>/dev/null || true)" != installed ]; then
      missing="$missing $package"
    fi
  done
  if [ -n "$missing" ]; then
    apt-get update
    # The list is built from fixed package names above.
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends $missing
  fi
  download() {
    curl --disable --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
      --retry 3 --connect-timeout 15 --max-time 360 -o "$2" "$1"
  }
  download "https://github.com/emqx/emqx/releases/download/v5.8.9/emqx-5.8.9-ubuntu24.04-$arch.tar.gz" "$stage/emqx.tar.gz"
  download "https://bg5esn.com/share/fmo/sas/v1.3.0/linux-$sas_arch.tar.gz" "$stage/sas.tar.gz"
  verify "$emqx_hash" "$stage/emqx.tar.gz"
  verify "$sas_hash" "$stage/sas.tar.gz"

  mkdir -m 0755 "$stage/tree" "$stage/tree/emqx" "$stage/tree/sas" "$stage/tree/units" "$stage/tree/roots"
  tar --extract --gzip --file "$stage/emqx.tar.gz" --directory "$stage/tree/emqx" --no-same-owner --no-same-permissions
  tar --extract --gzip --file "$stage/sas.tar.gz" --directory "$stage/tree/sas" --no-same-owner --no-same-permissions
  chmod -R u+rwX,go+rX,go-w "$stage/tree"
  [ -x "$stage/tree/emqx/bin/emqx" ] && [ -f "$stage/tree/sas/sas" ] || die "上游压缩包结构异常。"
  # SAS ships the executable with its execute bits unset.
  chmod 0755 "$stage/tree/sas/sas"
  # The tarball uses relative data/ and log/ paths. Keep them outside the immutable install.
  rm -rf -- "$stage/tree/emqx/data" "$stage/tree/emqx/log"
  ln -s "$state/emqx" "$stage/tree/emqx/data"
  ln -s "$state/emqx-log" "$stage/tree/emqx/log"
  install -m 0755 "$source_dir/run-sas.sh" "$source_dir/run-emqx.sh" "$stage/beacon" "$stage/tree/"
  install -m 0644 "$source_dir"/units/*.service "$stage/tree/units/"
  install -m 0644 "$source_dir/roots/bg5esn.json" "$source_dir/roots/rf-link-root-production-v1.json" "$stage/tree/roots/"
  touch "$stage/tree/.installed"
  mv -T -- "$stage/tree" "$prefix"
fi

for account in $accounts; do
  if ! getent passwd "$account" >/dev/null; then
    useradd --system --user-group --home-dir "$state" --no-create-home --shell /usr/sbin/nologin "$account"
  fi
done

beacon=rf-link-native-beacon
sas=rf-link-native-sas
emqx=rf-link-native-emqx
install -d -m 0755 "$state" "$conf"
for dir in beacon exchange sas sas-marker emqx emqx-log broker-marker dashboard; do
  [ ! -L "$state/$dir" ] || die "状态路径不可为符号链接：$state/$dir"
done
install -d -m 0700 -o "$beacon" -g "$beacon" "$state/beacon"
install -d -m 0755 -o "$beacon" -g "$beacon" "$state/exchange"
install -d -m 0700 -o "$sas" -g "$sas" "$state/sas"
install -d -m 0755 -o "$sas" -g "$sas" "$state/sas-marker"
install -d -m 0700 -o "$emqx" -g "$emqx" "$state/emqx" "$state/emqx-log"
install -d -m 0755 -o "$emqx" -g "$emqx" "$state/broker-marker"
install -d -m 2750 -o "$beacon" -g "$emqx" "$state/dashboard"

settings_temp=$(mktemp "$conf/.settings.XXXXXXXX")
install -m 0640 -o root -g "$beacon" "$stage/settings.json" "$settings_temp"
mv -fT "$settings_temp" "$conf/settings.json"
for unit in $services; do
  install -m 0644 "$prefix/units/$unit.service" "$unit_dir/$unit.service"
done
systemctl daemon-reload
systemctl enable rf-link-native-beacon.service rf-link-native-sas.service rf-link-native-emqx.service
systemctl restart rf-link-native-beacon.service
systemctl start rf-link-native-sas.service rf-link-native-emqx.service
printf '%s\n' '原生服务已安装，申请和认证进度请运行：' \
  '  sudo /opt/rf-link-server/beacon native-stack status' \
  '  sudo journalctl -fu rf-link-native-beacon.service'
