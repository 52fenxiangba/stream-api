# 溪流 API 覆盖升级、恢复与首次部署

本次为 v5.2.1 正式包，包含调用追踪、数据库监控、Webhook 重发、批量结算失败处理、流量重试、消费对账和可选的请求防重。请先在隔离环境验证后再安排升级。模板和静态文件已编入程序。不要把压缩包直接解压到运行目录或公开网站目录。

## 后台入口和找回

升级后先用原 /admin/login 登录。前台已移除后台链接。在 /admin/settings 中输入路径，例如 /admin/your-private-name，提交前请将示例改为自己的后缀。保存需管理员当前密码和图形验证码。新入口对所有后台人员生效。保持登录，在无痕窗口验证新地址后再退出。留空保存可恢复默认地址。不同入口不能替代强密码和登录验证。

忘记入口时先查看已登录的后台设置。如果没有登录会话，可在宝塔 root 终端执行下面的只读查询。会短暂停服，不修改数据库或密码。

```bash
cd /www/server/stream-api/data && (
  set -e
  systemctl stop stream-api
  trap 'systemctl start stream-api' EXIT
  ../stream-api --show-admin-login
)
```

## 安装远程升级命令

标准宝塔 Linux x86_64 安装可用。需要 bash、curl、python3、unzip、flock 和 sha256sum。在可信的已校验 Linux 包解压目录中执行 install -m 0700 stream-update /usr/local/bin/stream-update。此操作会替换已有同名命令，请先备份自定义脚本。

| 命令 | 操作 |
|---|---|
| stream-update check | 查看 GitHub 最新正式版，不停服 |
| stream-update download v5.2.1 | 下载指定正式版并核对摘要，不停服 |
| stream-update apply v5.2.1 | 离线校验并安装预下载版本 |
| stream-update | 获取最新正式版并升级，相同程序跳过停服 |
| stream-update backups | 查看备份名称 |
| stream-update rollback snapshot.XXXXXXXX | 使用已缓存脚本仅回退程序，替换为实际备份名 |

缓存位于 /root/.stream-update，仅 root 使用。升级包必须含 deploy.sh、stream-api 和 stream-api.sha256。网络下载依赖 GitHub Releases 的 SHA256，拒绝不带摘要的版本。升级前先做异地备份。选定旧版前确认数据兼容性，恢复旧库见下文。首次使用工具前如果没有缓存的回退脚本，请使用原部署包中的 deploy.sh。

## 已有宝塔站点

先在宝塔终端用 root 查看实际服务。若使用进程守护器、Docker 或自定义路径，跳到下方手动升级。

```bash
uname -m
systemctl show stream-api.service -p User -p WorkingDirectory -p ExecStart
df -h /www/server
```

标准安装应显示 x86_64、用户 stream-api、工作目录 /www/server/stream-api/data、启动文件 /www/server/stream-api/stream-api。确认剩余空间能存放完整备份和新程序。预约维护时间，暂停外部写入，等待在途交易完成。先把后台数据库快照和配置加密存到服务器外。

将 Linux amd64 ZIP 上传并解压到全新私有目录，例如 /tmp/apixiangmu。该目录必须由 root 持有，仅允许 root 写入，并确认文件来自可信发布包。不要在共享可写目录中以 root 执行脚本。进入能看到 deploy.sh 的目录。下面命令逐条执行，任何报错立即停下。

```bash
cd /tmp/apixiangmu
# 如已解压则跳过下一行
unzip -o stream-api-v5.2.1-linux-amd64.zip
bash deploy.sh check
bash deploy.sh upgrade
```

check 核对默认服务、旧站健康、端口及新程序校验值。upgrade 会停服，备份旧程序、stream.db、service.env 和存在的 initial.env，然后只换程序并启动。其他 data 内容、反向代理、证书、服务单元和配置均保留。**记下终端打印的 snapshot.XXXXXXXX 名称**。脚本备份位于 /www/server/stream-api-backups/，与应用自身的 data/backups/ 分开。另有自定义资源时需单独备份。备份含密钥，禁止公开。

## 验收与故障处理

```bash
systemctl status stream-api.service --no-pager
journalctl -u stream-api.service -n 80 --no-pager
sha256sum /www/server/stream-api/stream-api
cat stream-api.sha256
```

核对两行哈希，访问首页、/openapi.json、/admin/login。重新登录后核对原有用户、余额、订单、接口配置和免费调试结果，再恢复流量。若出现空站，立即停服核对 WorkingDirectory 与 stream.db，切勿重新注册或初始化。检查未通过时脚本可能保持停服。若备份失败且旧程序及库确认未变，可用 systemctl start stream-api.service 恢复旧服务。

## 只回退程序，保留当前订单

旧版不识别请求防重标识，回退前先停止自动重试。回退期间的余额变化可能被新版标为流水不连续，需人工核对。进入原解压目录，先列出备份，替换下方示例名称为**升级前**的备份名。脚本会再次备份当前状态。跨版本回退前核对数据库兼容性。

```bash
cd /tmp/apixiangmu
ls -lt /www/server/stream-api-backups/
bash deploy.sh rollback snapshot.XXXXXXXX
```

## 灾难恢复，程序和数据库一起还原

**会覆盖当前数据库。** 仅在确认库丢失、损坏或必须回到指定快照时使用。先关闭外部写入与支付回调，另存当前数据，核对快照时间之后的订单、退款、充值和余额并准备补账。无法确认时不要执行。以下命令要求完整的脚本备份和明确的 RESTORE_DB 参数。

```bash
cd /tmp/apixiangmu
bash deploy.sh restore snapshot.XXXXXXXX RESTORE_DB
```

脚本保留当前环境配置。确需恢复配置时，停服后人工核对备份 service.env 与当前域名、端口、密钥的差异再替换，保持 root 所有及 0600 权限。不要重新启用旧初始密码。再次执行验收并完成对账。服务器全丢失时先在同版本新机重建账号和服务，再停服恢复异地备份。

## 手动升级和 Windows

1. 记录原启动命令、账号、环境变量和工作目录，关闭自动拉起并停止旧进程。完整复制程序、配置和工作目录到可信的独立备份目录。确认备份中有非空 stream.db。数据库位于进程工作目录，可能与程序目录不同。
2. Linux 只替换 stream-api 并恢复原所有者与执行权限。Windows 只替换 stream-api.exe。用原工作目录和原启动方式启动，切勿在解压目录直接双击升级。若失败，停服并换回旧程序。恢复数据库前遵守上方交易核对要求。容器部署应保留原数据卷并更新镜像。
3. 在 Windows 上可用 Get-FileHash .\stream-api.exe 核对 SHA256SUMS.txt。源码恢复请把源码包解压到新目录后比较差异，勿覆盖未提交修改。源码包不含数据库、真实配置或 Git 历史。

## 全新安装

仅限没有旧站的宝塔 Linux x86_64 服务器。解压 Linux 包后运行以下命令，按提示输入自己的 HTTPS 域名。

```bash
bash install.sh --check
bash install.sh --wizard
```

宝塔新建 HTTPS 站点，反向代理到安装输出的本机地址，默认 http://127.0.0.1:8080。保留 Host，覆盖 X-Real-IP 为真实客户端地址，仅在可信本机代理下设置 TRUST_LOCAL_PROXY=1。登录 /admin/login，账号 admin，初始密码在 /www/server/stream-api/initial.env。确认登录并修改密码后清空 initial.env 并重启服务。Windows 首次运行请按 README.md 设置 ADMIN_PASSWORD。更多配置见 OPERATIONS.md。
