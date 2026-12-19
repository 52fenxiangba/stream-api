#!/usr/bin/env bash
# Maintenance for the default install.sh layout only.
set -euo pipefail
umask 077
cd -- "$(dirname -- "$0")"
app=/www/server/stream-api
unit=stream-api.service
store=/www/server/stream-api-backups
action=${1:-check}
fail(){ echo "$*" >&2; exit 1; }
[[ $EUID == 0 && $(uname -m) == x86_64 && $(uname -s) == Linux ]] || fail '需要 Linux x86_64 和 root'
for bin in systemctl sha256sum curl install mktemp flock awk cmp; do
  command -v "$bin" >/dev/null || fail "缺少 $bin"
done
[[ -d $app && -d $app/data && ! -L $app && ! -L $app/data && ! -L $store ]] || fail '请核对标准安装路径'
exec 9>"$app/.maintenance.lock"
flock -n 9 || fail '另一个维护任务正在运行'
[[ $(systemctl show -p WorkingDirectory "$unit") == "WorkingDirectory=$app/data" &&
   $(systemctl show -p User "$unit") == User=stream-api &&
   $(systemctl show -p ExecStart "$unit") == *"path=$app/stream-api ;"* ]] || fail '服务路径或账号不符，已停止'
for f in stream-api service.env; do
  [[ -s $app/$f && ! -L $app/$f ]] || fail "请核对 $app/$f"
done
[[ ! -L $app/data/stream.db ]] || fail '不支持数据库软链接'
port=$(awk -F: '/^LISTEN=127[.]0[.]0[.]1:/{print $NF}' "$app/service.env")
[[ $port =~ ^[0-9]{1,5}$ ]] || fail '请核对 service.env 的 LISTEN'
health(){
  systemctl is-active --quiet "$unit" &&
    curl --noproxy '*' -fsS --max-time 3 "http://127.0.0.1:$port/openapi.json" -o /dev/null
}
case "$action" in
  check|upgrade)
    [[ $(awk 'NR==1{print $2}' stream-api.sha256) == stream-api ]] || fail '缺少校验信息'
    sha256sum -c stream-api.sha256
    src=$PWD/stream-api
    [[ ! $src -ef $app/stream-api ]] || fail '请在单独目录解压'
    health || fail '旧服务健康检查失败，请先核对服务与端口'
    ;;
  rollback|restore)
    [[ ${2:-} =~ ^snapshot\.[a-zA-Z0-9]+$ ]] || fail '请指定 snapshot. 开头的备份名'
    prior=$store/$2
    [[ -d $prior && ! -L $prior ]] || fail '找不到备份'
    (cd "$prior" && sha256sum -c SHA256SUMS && grep -q '  stream-api$' SHA256SUMS)
    src=$prior/stream-api
    [[ -s $src ]] || fail '备份程序缺失'
    if [[ $action == restore ]]; then
      [[ -s $prior/stream.db && ${3:-} == RESTORE_DB ]] && grep -q '  stream.db$' "$prior/SHA256SUMS" || fail '请先核对新增交易与备份数据库，再使用 RESTORE_DB'
    fi
    ;;
  *) fail '支持 check、upgrade、rollback、restore';;
esac
if [[ $action != restore ]]; then
  [[ -s $app/data/stream.db ]] || fail '当前数据库缺失，禁止创建空站'
fi
if [[ $action == check ]]; then echo "检查通过 $app 端口 $port"; exit 0; fi
install -d -m 0700 -o root -g root "$store"
snap=$(mktemp -d "$store/snapshot.XXXXXXXX")
echo "本次停服备份目录 $snap"
systemctl stop "$unit"
trap 'echo "操作未完成，请核对服务状态及备份目录 $snap，勿直接恢复旧库" >&2' ERR
cp -p "$app/stream-api" "$app/service.env" "$snap/"
if [[ -f $app/initial.env ]]; then cp -p "$app/initial.env" "$snap/"; fi
if [[ -f $app/data/stream.db ]]; then cp -p "$app/data/stream.db" "$snap/"; cmp "$app/data/stream.db" "$snap/stream.db"; fi
cmp "$app/stream-api" "$snap/stream-api"
(cd "$snap" && sha256sum -- * > SHA256SUMS.tmp && mv SHA256SUMS.tmp SHA256SUMS && sha256sum -c SHA256SUMS)
echo "仅回退程序命令  bash deploy.sh rollback ${snap##*/}"
replace(){
  local tmp
  tmp=$(mktemp "${2}.new.XXXXXXXX")
  install -m "$3" -o "$4" -g stream-api "$1" "$tmp"
  cmp "$1" "$tmp"
  mv -fT "$tmp" "$2"
}
if [[ $action == restore ]]; then
  replace "$prior/stream.db" "$app/data/stream.db" 0600 stream-api
fi
replace "$src" "$app/stream-api" 0750 root
systemctl start "$unit"
for i in {1..15}; do
  if health 2>/dev/null; then echo "服务检查通过，保留备份 $snap"; exit 0; fi
  sleep 1
done
fail "启动检查失败，请查看 journalctl -u $unit -n 80，备份位于 $snap"
