#!/usr/bin/env bash
# Stream API · standard install.sh layout, Linux amd64
set -euo pipefail
umask 077
export LC_ALL=C
app=/www/server/stream-api
svc=stream-api.service
unit=/etc/systemd/system/$svc
base=/root/stream-migration
mode=${1:-help}
script=$(readlink -f -- "$0")
remote=
fail(){ echo "$*" >&2; exit 1; }
case "$mode" in
  check|preflight|pack|trial|restore|verify) ;;
  move)
    [[ ${2:-} =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]*$ ]] || fail '请填写新机 IPv4 或主机名'
    sshport=${3:-22}
    [[ $sshport =~ ^[1-9][0-9]{0,4}$ ]] && ((sshport<=65535)) || fail 'SSH 端口无效'
    remote="root@$2"
    link=(ssh -T -p "$sshport" -o ConnectTimeout=20 -o ServerAliveInterval=30 "$remote")
    mode=pack;;
  *) echo '旧机 preflight 或 move 新机IP [SSH端口] 或 trial 或 pack | 新机 check [端口] 或 verify 包路径 或 restore 包路径 [新端口]'; exit 2;;
esac
[[ $EUID == 0 && $(uname -s) == Linux && $(uname -m) == x86_64 ]] || fail '需要 Linux x86_64 和 root'
for bin in systemctl curl tar sha256sum flock gpg awk grep sed mktemp df du od install; do
  command -v "$bin" >/dev/null || fail "缺少 $bin"
done
[[ -d /run/systemd/system && -d /www/server ]] || fail '需要宝塔目录 /www/server 和 systemd'
install -d -m 0700 "$base"
opts=$(gpg --dump-options)
legacy_home=
if ! grep -qx -- --pinentry-mode <<<"$opts" && gpg --version | grep '^gpg .* 2[.]0[.]' >/dev/null; then
  # GnuPG 2.0 runs the entire job as one agent child, before any locks or downtime.
  if [[ -z ${STREAM_MOVE_AGENT_HOME:-} ]]; then
    command -v gpg-agent >/dev/null || fail '缺少 gpg-agent，请安装 gnupg2'
    legacy_home=$(mktemp -d "$base/agent.XXXXXXXX")
    trap 'if [[ $legacy_home == "$base"/agent.???????? ]]; then rm -rf -- "$legacy_home"; fi' EXIT
    unset GPG_AGENT_INFO
    export STREAM_MOVE_AGENT_HOME="$legacy_home" GNUPGHOME="$legacy_home"
    gpg-agent --homedir "$legacy_home" --daemon bash "$script" "$@"
    exit 0
  fi
  legacy_home=$STREAM_MOVE_AGENT_HOME
  [[ $legacy_home == "$base"/agent.???????? && -d $legacy_home ]] || fail 'GPG 临时目录异常'
  unset STREAM_MOVE_AGENT_HOME
  echo 'GnuPG 2.0 兼容模式，整次任务共用一个临时代理'
else
  unset GPG_AGENT_INFO
fi
exec 8>"$base/move.lock"
flock -n 8 || fail '另一个迁移任务正在运行'
port_ok(){
  [[ $1 =~ ^[1-9][0-9]{3,4}$ ]] && (( $1 <= 65535 && $1 >= 1024 )) || fail '端口须为 1024–65535'
}
free_port(){
  port_ok "$1"
  local used
  used=$(ss -H -ltn "sport = :$1") || fail '端口检查失败'
  [[ -z $used ]] || fail "端口 $1 已占用"
}
port_of(){
  awk -F: '/^LISTEN=127[.]0[.]0[.]1:/{print $NF}' "$1"
}
fresh(){
  for bin in ss useradd getent; do command -v "$bin" >/dev/null || fail "缺少 $bin"; done
  [[ -x /usr/sbin/nologin && -d /etc/systemd/system ]] || fail '缺少系统服务环境'
  [[ ! -e $app && ! -L $app && ! -e $unit && ! -L $unit ]] || fail '目标站点或服务已存在，拒绝覆盖'
  if id stream-api >/dev/null 2>&1 || getent group stream-api >/dev/null || systemctl cat "$svc" >/dev/null 2>&1; then
    fail '新机已有同名服务、用户或组，拒绝覆盖'
  fi
}
space(){
  local available
  available=$(df -Pk "$1" | awk 'NR==2 {print $4}')
  [[ $available =~ ^[0-9]+$ ]] && ((available > $2 + 65536)) || fail "$1 磁盘空间不足"
}
health(){
  for i in {1..20}; do
    if systemctl is-active --quiet "$svc" && curl --noproxy '*' -fsS --max-time 3 "http://127.0.0.1:$1/openapi.json" -o /dev/null 2>/dev/null; then return 0; fi
    sleep 1
  done
  return 1
}
if [[ $mode == check ]]; then
  fresh
  if [[ -n ${2:-} ]]; then free_port "$2"; fi
  if [[ -n ${3:-} ]]; then
    [[ $3 =~ ^[0-9]+$ ]] || fail '容量参数错误'
    space "$base" "$((4*$3))"
    space /www/server "$3"
  fi
  df -h "$base" /www/server
fi

tmp=$(mktemp -d "$base/work.XXXXXXXX")
resume=0
new=0
cleanup(){
  code=$?
  trap - EXIT
  set +e
  if ((resume)); then
    systemctl enable "$svc" && systemctl start "$svc" && health "$port" && echo '旧机已恢复运行，健康检查通过' || { echo '旧机恢复失败，请立即检查服务' >&2; code=1; }
  fi
  if ((new)); then
    systemctl stop "$svc" || echo '请立即确认新机服务已停止' >&2
    systemctl disable "$svc"
    echo '新机启动未完成，保留现场。请检查 journalctl -u stream-api -n 80' >&2
  fi
  if [[ $tmp == "$base"/work.???????? ]]; then rm -rf -- "$tmp"; fi
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
home=${legacy_home:-$tmp/gpg}
if [[ -z $legacy_home ]]; then mkdir -m 0700 "$home"; fi
g=(gpg --no-options --homedir "$home" --batch --no-tty)
if grep -qx -- --pinentry-mode <<<"$opts"; then
  g+=(--pinentry-mode loopback)
fi
encrypt(){ "${g[@]}" --passphrase-file "$key" --symmetric --cipher-algo AES256 --force-mdc --output "$1"; }
decrypt(){ "${g[@]}" --passphrase-file "$key" --decrypt "$1"; }
key=$tmp/probe.key
od -An -N32 -tx1 /dev/urandom | tr -d ' \n' >"$key"
echo >>"$key"
grep -Eq '^[a-f0-9]{64}$' "$key" || fail '生成密钥失败'
echo '正在验证加密和解密，未停服'
echo stream-api >"$tmp/probe"
encrypt "$tmp/probe.gpg" <"$tmp/probe" &&
  decrypt "$tmp/probe.gpg" | cmp - "$tmp/probe" ||
  fail 'GPG 自检失败，尚未停服，请检查 gpg 和 gpg-agent 版本'
echo '加密及解密自检通过'
if [[ $mode == check ]]; then echo '新机基础检查通过，尚未安装'; exit 0; fi
files=(stream-api service.env data/stream.db)
if [[ $mode == pack || $mode == trial || $mode == preflight ]]; then
  [[ -f $unit && ! -L $app && ! -L $app/data ]] || fail '仅支持标准安装'
  [[ $(systemctl show -p WorkingDirectory "$svc") == "WorkingDirectory=$app/data" &&
     $(systemctl show -p User "$svc") == User=stream-api &&
     $(systemctl show -p ExecStart "$svc") == *"path=$app/stream-api ;"* ]] || fail '旧机服务路径或账号不符'
  [[ $(systemctl show --all -p DropInPaths "$svc") == DropInPaths= ]] || fail '服务存在外部覆盖配置，请先核对'
  if grep -E '^[[:space:]]*Environment(File)?=' "$unit" | grep -Fvx -e "EnvironmentFile=$app/service.env" -e "EnvironmentFile=-$app/initial.env" >/dev/null; then fail '存在非标准服务环境变量，请先核对'; fi
  systemctl is-enabled --quiet "$svc" || fail '旧服务未设为开机启动，请先核对'
  exec 9>"$app/.maintenance.lock"
  flock -n 9 || fail '正在升级或备份'
  cd "$app"
  if [[ -f initial.env ]]; then files+=(initial.env); fi
  for f in "${files[@]}"; do [[ -f $f && ! -L $f ]] || fail "文件异常 $f"; done
  [[ -s data/stream.db && -x stream-api && -s service.env ]] || fail '缺少程序、配置或数据库'
  port=$(port_of service.env)
  port_ok "$port"
  health "$port" || fail '旧服务健康检查未通过'
  size=$(du -ck --apparent-size "${files[@]}" | awk 'END{print $1}')
  space "$base" "$size"
  if [[ $mode == preflight ]]; then echo "旧机预检通过，端口 $port，服务保持运行"; exit 0; fi
  if [[ -n $remote ]]; then
    echo "检查目标 $remote，原服务仍运行。请先核实 SSH 主机指纹。"
    dest=$("${link[@]}" 'umask 077; mktemp -d /root/stream-incoming.XXXXXXXX')
    [[ $dest =~ ^/root/stream-incoming\.[A-Za-z0-9]{8}$ ]] || fail '新机临时目录异常'
    "${link[@]}" "cd $dest && cat >move.sh && bash move.sh check $port $size" <"$script"
    echo "新机接收目录 $dest"
  fi
  out=$(mktemp -d "$base/$mode-$(date +%Y%m%d-%H%M%S).XXXXXXXX")
  key=$out/migration.key
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n' >"$key"
  echo >>"$key"
  grep -Eq '^[a-f0-9]{64}$' "$key" || fail '生成密钥失败'
  echo "正在停服打包，原监听端口 $port"
  resume=1
  systemctl stop "$svc"
  if [[ $mode == pack ]]; then systemctl disable "$svc"; fi
  echo "$mode" >"$tmp/mode"
  sha256sum "${files[@]}" >"$tmp/SHA256SUMS"
  tar -cf - "${files[@]}" -C "$tmp" mode SHA256SUMS |
    encrypt "$out/site.part"
  decrypt "$out/site.part" | tar -tf - >/dev/null
  sha256sum -c "$tmp/SHA256SUMS"
  cp "$tmp/SHA256SUMS" "$out/checksums"
  mv "$out/site.part" "$out/site.tar.gpg"
  if [[ $mode == pack ]]; then
    resume=0
    echo '正式包已完成，旧机保持停服并关闭自启。禁止双机同时运行。'
  else
    echo '试包只能 verify，退出前恢复旧机。'
  fi
  echo "只传输此文件 $out/site.tar.gpg"
  echo "单独查看密钥  cat $key"
  if [[ -n $remote ]]; then
    echo '即将传输。若网络中断，请先核对新机是否已经启动，禁止直接双开。'
    "${link[@]}" "cd $dest && umask 077 && cat >site.tar.gpg" <"$out/site.tar.gpg"
    "${link[@]}" "cd $dest && bash move.sh restore site.tar.gpg" <"$key"
  fi
  exit 0
fi

archive=${2:-}
[[ -f $archive && -s $archive ]] || fail '请指定迁移包路径'
archive=$(readlink -f -- "$archive")
if [[ $mode == restore ]]; then fresh; fi
key=$tmp/key
read -rsp '输入旧机 64 位迁移密钥（不回显） ' secret
echo
[[ $secret =~ ^[a-f0-9]{64}$ ]] || fail '密钥格式错误'
printf '%s\n' "$secret" >"$key"
unset secret
cd "$tmp"
decrypt "$archive" >site.tar
tar -tf site.tar >list
if grep -Fxq initial.env list; then files+=(initial.env); fi
printf '%s\n' "${files[@]}" mode SHA256SUMS >expected
cmp expected list || fail '迁移包内容不符'
mkdir data
for f in "${files[@]}" mode SHA256SUMS; do tar -xOf site.tar "$f" >"$f"; done
sha256sum "${files[@]}" >actual
cmp actual SHA256SUMS || fail '文件校验失败'
[[ -s data/stream.db && -s stream-api && -s service.env ]] || fail '缺少站点数据'
port=$(port_of service.env)
port_ok "$port"
echo "解密和校验通过，原端口 $port，类型 $(cat mode)"
if [[ $mode == verify ]]; then exit 0; fi
[[ $(cat mode) == pack ]] || fail '试包不能启动，请使用正式包'
if [[ -n ${3:-} ]]; then
  port_ok "$3"
  port=$3
  sed -i "s/^LISTEN=.*/LISTEN=127.0.0.1:$port/" service.env
fi
free_port "$port"
space /www/server "$(du -ck --apparent-size "${files[@]}" | awk 'END{print $1}')"
useradd --system --user-group --home-dir "$app" --no-create-home --shell /usr/sbin/nologin stream-api
install -d -m 0750 -o root -g stream-api "$app"
install -d -m 0700 -o stream-api -g stream-api "$app/data"
install -m 0750 -o root -g stream-api stream-api "$app/stream-api"
install -m 0600 -o stream-api -g stream-api data/stream.db "$app/data/stream.db"
install -m 0600 service.env "$app/service.env"
if [[ -f initial.env ]]; then install -m 0600 initial.env "$app/initial.env"; fi
for f in "${files[@]}"; do cmp "$f" "$app/$f"; done
cat >"$unit" <<'SERVICE'
[Unit]
Description=Stream API
After=network.target
[Service]
User=stream-api
Group=stream-api
WorkingDirectory=/www/server/stream-api/data
EnvironmentFile=/www/server/stream-api/service.env
EnvironmentFile=-/www/server/stream-api/initial.env
ExecStart=/www/server/stream-api/stream-api
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=/www/server/stream-api/data
[Install]
WantedBy=multi-user.target
SERVICE
chmod 0644 "$unit"
systemctl daemon-reload
new=1
systemctl enable "$svc"
systemctl start "$svc"
health "$port" || fail '启动检查失败'
new=0
echo "迁移成功，宝塔反向代理目标 http://127.0.0.1:$port"
echo '请核对后台用户、订单、密钥和回调，再切换 DNS。'
