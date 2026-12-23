# 溪流 API 宝塔整站迁移

适用于 install.sh 安装的 Linux x86_64 单机版，旧机应用目录 /www/server/stream-api，工作目录 data，系统服务 stream-api。新机需要已安装宝塔、systemd 和相同架构，不能已有同名应用、服务或账号。两端以 root 使用 Bash，需 gpg、tar、curl、flock、sha256sum 等命令。新机还需 ss、useradd、getent，自动模式需旧机能通过 SSH 以 root 登录新机。没有 root SSH 时用手动模式，不必开放密码登录。

## 迁移范围

- 原样迁移正在使用的 stream-api 程序、service.env、data/stream.db 及存在的 initial.env。用户、余额、订单、接口、后台入口与数据库内配置随库迁移。保留旧版本，迁移不自动升级。新机按标准模板重建服务、账户、文件权限与开机启动。
- 不迁移宝塔面板、Nginx、证书、DNS、外部 Redis、外置证书文件、历史备份、系统任务、独立升级命令或服务自定义覆盖配置。提前在新机安排好外部依赖，核实 STREAM_CONFIG_KEY 随 service.env 保存。数据库以外的自定义文件请另行备份。重启后需要重新登录。
- 旧机和新机的 /root 下需留足空间，自动模式预检按源文件合计约四倍加余量估算。站点较大时停机时间包含打包和传输。迁移包及密钥均为敏感文件，不得放在网站目录、群聊或 Git 仓库。

## 自动迁移

**GnuPG 2.0.22 请在两端使用 v1.2 或更新的脚本。** v1.1 可能在解密前再次启动代理并报 “a gpg-agent is already running”。v1.2 对整次任务只启动一个独立代理，无需停止系统代理。任务结束后临时代理输出 “parent process died - shutting down” 属于退出日志，是否成功以预检通过或正式包路径为准。

旧机先执行 `bash /root/stream-move.sh preflight`。此命令不会停止服务，使用临时数据验证 GPG 加密和解密，并检查实际端口、运行状态和空间。看到“旧机预检通过”后再进行正式打包。脚本对 GnuPG 2.0 单独启动临时 gpg-agent。若提示 No agent running，请保留原站运行，检查 `gpg --version` 和 `gpg-agent --version`，不要传输失败生成的 site.part 或单独的密钥文件。

先在两端检查环境、做好独立异地备份，并在新机准备 api.52fxb.com 的 HTTPS 站点和反向代理。建议提前调低 DNS TTL。暂停下单、充值和对外写入，确认在途交易结束。用宝塔终端分别运行，下面的 IP 和 SSH 端口请换成实际值。

旧机可先执行试包，试包也会短暂停服，正常完成后旧机自动恢复。正式迁移无需先做试包。

```bash
bash /root/stream-move.sh trial
```

在旧机执行正式迁移。SSH 首次连接需核对目标主机指纹，可能多次要求认证。保持终端在线。

```bash
bash /root/stream-move.sh move 192.0.2.10 22
```

脚本先把自身传至新机私有目录做检查。通过后停旧机并关闭自启，GPG 加密打包，传输到新机，单独通过 SSH 标准输入传递密钥。新机校验文件、安装并检查本机 /openapi.json。若 SSH 中断，先查两端状态，切勿重复执行或同时启动。正式包成功生成后旧机保持停止，即使后续传输失败也不会自动重启。尚未完成正式打包时，脚本遇到普通错误会尝试恢复旧服务。

## 分步搬迁或传输中断

两台机器都上传脚本到 /root/stream-move.sh。以下示例使用原站 18080 端口。若需改端口，在 restore 后的包路径末尾追加新端口，并同步修改反代。

1. 新机预检 `bash /root/stream-move.sh check 18080`。
2. 旧机正式打包 `bash /root/stream-move.sh pack`。已有完整正式包且旧机一直停服时，直接使用该包。
3. 仅通过可信通道将输出目录内的 site.tar.gpg 传到新机 /root/site.tar.gpg。按旧机输出的 cat 命令查看对应 migration.key，切勿把密钥发给他人。
4. 新机校验 `bash /root/stream-move.sh verify /root/site.tar.gpg`。粘贴密钥时不回显。trial 生成的包只可校验。
5. 新机正式导入 `bash /root/stream-move.sh restore /root/site.tar.gpg`。再次输入密钥。新机已有应用时脚本不会覆盖。安装中途失败保留现场，先检查服务日志，不要删除数据库。

## 验收、切换与撤回

新机检查 `systemctl status stream-api --no-pager` 和 `curl -fsS http://127.0.0.1:18080/openapi.json -o /dev/null`。宝塔将原域名反代至脚本输出的地址，保持 Host 和原有真实 IP 头。先用本机 hosts 指向新 IP 测试 HTTPS、后台登录、用户、订单、余额、接口、邮件和支付回调配置。检查上游 IP 白名单及 Redis 连通性。通过后切换 A 记录，若启用 IPv6 同时检查 AAAA。不要把应用内部端口直接开放到公网。

新站启动时即可能处理回调、推送和定时任务。撤回前必须确认新机已停服并关闭自启，核对两端订单、余额、退款及队列。若新机已经产生业务变更，先备份和对账，避免用旧库覆盖新交易。只有确认旧库可直接恢复时才在旧机执行以下命令，并将 DNS 和反代切回。

```bash
systemctl enable stream-api
systemctl start stream-api
systemctl status stream-api --no-pager
```

验收后保留独立备份，妥善保管或按需清理 /root/stream-migration 和 /root/stream-incoming.* 中的临时包与密钥。
