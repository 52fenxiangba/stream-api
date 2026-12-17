#!/usr/bin/env bash
# 溪流 API · 宝塔 Linux amd64 首次安装
set -euo pipefail
umask 077
cd -- "$(dirname -- "$0")"
app=/www/server/stream-api
unit=/etc/systemd/system/stream-api.service
fail(){ printf '检查未通过 · %s\n' "$*" >&2; exit 1; }
[[ $(uname -s) == Linux && $(uname -m) == x86_64 ]] || fail '需要 Linux x86_64'
for bin in systemctl install id useradd curl sha256sum grep ss openssl chmod df awk; do
  command -v "$bin" >/dev/null || fail "缺少 $bin"
done
[[ -d /run/systemd/system ]] || fail '需要 systemd'
[[ -d /www/server/panel ]] || fail '未发现宝塔面板目录 /www/server/panel'
[[ -f stream-api && -f stream-api.sha256 ]] || fail '请先将 Linux 包完整解压至临时目录'
sha256sum -c stream-api.sha256 || fail '二进制校验失败'
[[ ! -e "$app" && ! -L "$app" && ! -e "$unit" && ! -L "$unit" ]] || fail '检测到已有安装，拒绝覆盖。请按手册备份后升级'
if id stream-api >/dev/null 2>&1; then fail '已存在 stream-api 账号，请核对旧安装'; fi
space=$(df -Pk /www/server | awk 'NR==2 {print $4}')
[[ $space =~ ^[0-9]+$ ]] && ((space>=131072)) || fail '安装目录可用空间不足 128 MiB'
[[ -x /usr/sbin/nologin ]] || fail '缺少 /usr/sbin/nologin'
port=${STREAM_PORT:-8080}
if [[ ${1:-} == --wizard ]]; then
  read -rp "本机监听端口 [$port] " choice
  port=${choice:-$port}
fi
[[ $port =~ ^[1-9][0-9]{3,4}$ ]] && ((port>=1024 && port<=65535)) || fail '端口应为 1024 到 65535'
listeners=$(ss -H -ltn "sport = :$port") || fail '无法检测监听端口'
[[ -z "$listeners" ]] || fail "端口 $port 已占用，可设置 STREAM_PORT"
echo "环境检查通过，计划使用 127.0.0.1:$port"
if [[ ${1:-} == --check ]]; then exit 0; fi
[[ $EUID == 0 ]] || fail '请使用 root 在服务器上执行首次安装'
[[ -w /www/server && -w /etc/systemd/system ]] || fail '目标目录不可写'
site=${1:-}
if [[ $site == --wizard ]]; then site=; fi
if [[ -z $site ]]; then read -rp '输入网站地址（例如 https://api.example.com） ' site; fi
[[ $site =~ ^https://[a-zA-Z0-9][a-zA-Z0-9.-]*[a-zA-Z0-9]$ ]] || fail '请填写 HTTPS 域名，不带路径、端口和末尾斜杠'
if [[ ${1:-} == --wizard ]]; then
  printf '站点 %s\n反向代理 http://127.0.0.1:%s\n安装目录 %s\n' "$site" "$port" "$app"
  read -rp '输入 INSTALL 创建服务，其他输入取消 ' answer
  [[ $answer == INSTALL ]] || exit 0
fi
useradd --system --user-group --home-dir "$app" --no-create-home --shell /usr/sbin/nologin stream-api
install -d -m 0750 -o root -g stream-api "$app"
install -d -m 0700 -o stream-api -g stream-api "$app/data"
install -m 0750 -o root -g stream-api stream-api "$app/stream-api"
admin=$(openssl rand -hex 18)
conf="$app/service.env"
printf 'SITE_URL=%s\nLISTEN=127.0.0.1:%s\nAUTO_BACKUP=1\n' "$site" "$port" > "$conf"
printf 'ADMIN_PASSWORD=%s\n' "$admin" > "$app/initial.env"
cat > "$unit" <<'SERVICE'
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
systemctl enable --now stream-api.service
for i in {1..12}; do
  if curl -fsS --max-time 3 "http://127.0.0.1:$port/openapi.json" -o /dev/null && [[ -s "$app/data/stream.db" ]]; then
    printf '启动成功。在宝塔将 %s 反代至 http://127.0.0.1:%s（设置 proxy_set_header X-Real-IP $remote_addr; 并在 service.env 添加 TRUST_LOCAL_PROXY=1）\n管理员入口 %s/admin/login，账号 admin。\n初始密码保存在 %s/initial.env，请妥善保存后清空该文件并重启服务。\n' "$site" "$port" "$site" "$app"
    exit 0
  fi
  sleep 1
done
fail '未能确认启动。请查看 systemctl status stream-api.service 及 journalctl -u stream-api.service，数据和配置均已保留'
