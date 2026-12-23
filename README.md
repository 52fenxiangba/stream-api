# 溪流 API v5.2.1

**[宝塔一键迁移说明](MIGRATE.md)** · [迁移脚本](stream-move.sh) · [升级与回退](DEPLOY.md)

**[官方网站 · api.52fxb.com](https://api.52fxb.com)**　[接入指南](https://api.52fxb.com/guide)　[在线接口文档](https://api.52fxb.com/openapi.json)

后台设置可修改登录地址，公开页面不再显示管理员入口。远程升级工具支持检查、预下载、指定版本和程序回退，详见 [部署手册](DEPLOY.md)。

服务监控页支持请求 ID 查询、异常步骤定位、数据库容量查看和健康评分。会员中心可手动重发失败的 Webhook。备份页记录版本变化，手动快照保存前自动校验。新增后台「消费与利润」自动对账和可选的 Idempotency-Key 请求防重。请先阅读 [部署与回滚](DEPLOY.md) 和 [计费说明](OPERATIONS.md#计费对账与重复请求保护)。

Go 1.27.4，内嵌 HTML 模板、CSS、SVG 与原生浏览器脚本。业务逻辑和支付均用 Go 编写。单进程 bbolt 数据库，无需 Node 或 MySQL。适合小型站点，暂不支持多实例共用数据库。

## 验证码升级提示

首次升级到 v1.7.0 请检查 /admin/auth。短信和邮箱附加验证默认关闭，已有 SMTP 配置的站点如需延续旧版邮箱注册与找回验证，请在对外开放前重新启用。图形验证码保留。详见 [验证码设置](OPERATIONS.md#v170-验证码设置)。

## 启动

在独立的可写目录运行程序。首次启动前将 ADMIN_PASSWORD 设为至少 12 字节的随机密码。没有配置时不会生成管理员，公开注册保留 admin 用户名。初始化成功后可从环境中移除密码，后续设置不会覆盖现有密码。

Windows PowerShell 7

```powershell
$env:ADMIN_PASSWORD = Read-Host -MaskInput '管理员初始密码'
.\stream-api.exe
```

Linux amd64 / 宝塔

宝塔新站可在临时目录解压 Linux 发布包，先运行 bash install.sh --check，再以 root 执行 bash install.sh https://api.example.com（替换为实际域名）。脚本采用 systemd，已有安装请按手册升级。以下为手动运行方式。

```bash
chmod 750 stream-api
export SITE_URL=https://api.example.com
export LISTEN=127.0.0.1:8080
read -rsp '管理员初始密码 ' ADMIN_PASSWORD
export ADMIN_PASSWORD
./stream-api
```

源码可直接运行 go run . ，测试使用 go test ./... 和 go vet ./...。默认地址 http://127.0.0.1:8080，后台 /admin/login，用户名 admin。宝塔建议使用独立低权限用户托管进程，固定工作目录，用 HTTPS 反代到上述端口，保留 Host，SITE_URL 使用实际公网源地址，不加尾斜杠。若代理覆盖 X-Real-IP 为真实客户端 IP，且程序仅监听回环地址，才启用 TRUST_LOCAL_PROXY=1。

数据保存在工作目录 stream.db，务必限制读取权限，尤其是 API 密钥。停服后复制该文件做备份，升级只换二进制文件。回滚时停服恢复匹配版本的程序与数据库，先核对新增交易。会话和验证码驻内存，重启后需要重新登录。不要将程序目录作为静态网站根目录。

## 使用

首页搜索或筛选分类，点击卡片查看中文文档、请求示例与在线调试。在会员中心查看或更换 X-API-Key。普通用户可调用免费接口，高级会员默认可批量生成 UUID。余额支付 9.90 元开通 30 天，续费累加。赞助单独统计。登录、注册、会员操作和管理操作使用五分钟一次性五位图形验证码（含音频入口），同一页面操作成功后获取新题。此验证码只能过滤简单脚本，公开运营应增加边缘防刷。

```bash
curl -G http://127.0.0.1:8080/v1/github --data-urlencode 'q=golang/go'
curl -H 'X-API-Key: YOUR_KEY' 'http://127.0.0.1:8080/v1/batch?q=3'
```

文本 q 最多 4096 字节。支持 GET、POST 表单、POST JSON（见 /guide），图片操作用 multipart/form-data，file 最大 4 MiB，限 400 万像素。GET 参数可能进入代理日志。禁止上传密钥及隐私信息。内置 500 项，默认展示 489 项，在线接口依赖上游配额和网络。详情见 OPERATIONS.md。

## 支付接入

仅 SITE_URL 使用 HTTPS 且渠道必填变量齐全时显示入口。通过进程环境配置，密钥文件使用绝对路径，放在仓库和网站目录外。RSA 私钥使用无口令 PKCS#8 PEM，验签公钥使用 PKIX PEM，至少 2048 位。

|渠道|环境变量|异步通知路径|
|---|---|---|
|易支付 V1|EPAY_URL 完整 HTTPS submit.php 地址、EPAY_PID、EPAY_KEY|/notify/epay|
|支付宝电脑网站支付 RSA2|ALI_APP 应用 ID、ALI_SELLER 收款账号 ID、ALI_PRIVATE 应用私钥文件、ALI_PUBLIC 支付宝公钥文件|/notify/alipay|
|微信 Native API v3 直连商户公钥模式|WX_APP、WX_MCH 商户号、WX_SERIAL 商户证书序列号、WX_PRIVATE 商户私钥文件、WX_PUBLIC 微信支付公钥文件、WX_PUBLIC_ID 微信支付公钥 ID、WX_KEY 32 字节 APIv3 密钥|/notify/wx|

通知地址自动拼接 SITE_URL。配置商户授权域名和回调放行，确保服务器校时准确。易支付按传统 MD5 签名协议实现，需确认服务商参数和两位小数金额格式。支付页面跳转不入账，入账依据为有效异步通知或已核实的商户查单结果。金额以分存储，交易去重、余额和订单状态在同一事务提交。下单失败或漏回调可能保留待支付订单，后台可以主动查单，自动补查和原路退款默认关闭，配置及限制详见 OPERATIONS.md。正式收款前逐渠道小额实测成功、失败、重复回调与账单核对，确认商户产品允许相应用途。

## 版本与检查

- v0.1.0 目录、调试、统计原型。
- v0.2.0 会员、管理、支付与赞助。
- v0.3.0 增加外部数据、瀑布流、分类搜索、深色模式、限流、SEO 和交易测试。保留旧版本用于回滚。
- v0.4.0 至 v0.8.0 新增工具、图片处理、运营与财务功能。
- v1.0.0 提供运营、支付与卡密功能。
- v5.1.1 线上巡检修复与视觉优化：将分类按钮 `data-icon` 重命名为 `data-glyph` 修复 Go `html/template` URL 转义显示 `%e2%8c%98` 的问题；为顶部 `.brand img` 增加失败自动回退默认 SVG 并在 `validLogoURL` 拒绝纯根地址；CSP 放行 `static.cloudflareinsights.com` 消除控制台报错；`/ranking` 接口调用榜限制前 30 项消除 3 万像素留白；`/status` 默认展示前 36 项并新增状态快捷筛选与“展开全部”按钮；修复 `/plans` 粘性表头颜色割裂、移动端快捷入口换行及 Hero 链接胶囊对比度。
- v5.1.0 在线改密与全量后台系统配置中心：会员中心（`/member`）与后台（`/admin/settings`）支持在线修改密码并自动刷新当前会话、强制其他设备下线；新增命令行无损重置参数 `./stream-api --reset-admin-password`（仅更新管理员密码，保留全部数据）；新增 `/admin/config` 全量系统配置中心与 `/admin/channels` 内联凭据配置，支持易支付/支付宝/微信（支持直接粘贴 PEM 原文或路径）、订单退款开关、AI 模型、SMTP/阿里云/腾讯云短信、上游白名单与 `UPSTREAM_*` 令牌、百度/IndexNow 推送、`METRICS_TOKEN`/告警/Redis（热重连）/自动备份/代理信任/升级参数全部后台可视化修改并即时热生效（敏感项不回显、留空保持、支持显式清空）。
- v5.0.0 新一代 AI 与企业级网关升级：新增原生 Streamable HTTP MCP Server（`POST /mcp`）与 OpenAI/Anthropic Function Calling 导出（`GET /tools.json`）；新增零代码多步编排（`POST/GET /v1/pipe`）与有界并发批量聚合（`POST /v1/multi`）及后台 `/admin/pipelines`；新增 `X-Request-Id`、`X-RateLimit-*`、`X-Billing-Mode` 网关响应头、P50/P95/P99 分位延迟与状态分布、Prometheus `GET /admin/metrics`（支持管理员会话或 `METRICS_TOKEN` Bearer 鉴权）及个人 HTTPS+HMAC-SHA256 Webhook 通知；新增一次性哈希密钥（`keyhash:`）、分应用分钟/日/消费限额、HMAC 请求防篡改签名（`X-Timestamp`+`X-Signature`）与 `X-Use-Auto` 自动计费回退；上线新一代在线调试器（6 语言实时代码同步 + 原生折叠 JSON 树/JSONPath 复制 + 响应 Diff）与零依赖 Go 官方 SDK（`/sdk/stream.go`）。
- v4.3.0 抗压与架构升级：`trackPage` 异步内存聚合与优雅停机刷盘；付费接口并发内存预占防 TOCTOU 上游放大；`/v1/` 会话 Cookie 跨站防刷；自动清理过期 `quota:ip:*` 与 90 天历史临时键；消除首页、会员中心与控制台 N+1 查询；`/admin/apis` 服务端筛选分页；全站动态响应 Gzip 压缩；统一出站 `publicDial` 与 `r.Context()` 透传；超时未支付订单禁发过期赠金；新增 `/captcha/new` 局部刷新、调试器 `Balance`/自定义密钥支持与 GitHub Actions `-race` CI。
- v4.2.0 安全加固与稳定性升级：修复图片处理除零与放大、Cron TZ 切片越界、JSON 深层嵌套及共享图等 DoS 隐患；隔离登录会话与有界验证码池，拦截审计日志超长注入；将 8 处 PBKDF2 校验移出全局写锁，增加优雅停机、后台异常恢复、CSP/HSTS 响应头及支付宝回调/推广返佣校验；优化目录快照 CAS、接口 O(1) 查找与本地工具派发、HTTP 连接池与正则预编译；修复 XML 命名空间保留、浮点除法误差、TOCSV/Unicode/假期等工具边界问题；增强 Node.js/Python SDK 并修复前端自定义品牌色、导航断点、暗色对比度与交互竞态。
- v4.1.0 在后台 SEO 页查看关键词对应的接口，批量补齐长尾词和 FAQ。在蜘蛛统计页查看上周和上月的来源访问、AI 爬虫及体检结果。支持手动内链、首页标题预览、失效图片检查和文章质量提示。详见[运行手册](OPERATIONS.md)。
- v4.0.0 开发者控制台增加按接口分成统计，会员中心增加 30 天接口消费。支持次数包阶梯优惠、密钥方法和有效期、后台全局搜索、批量迁移文案和 GEO 覆盖变化提醒。详见[运行手册](OPERATIONS.md)。
- v3.9.0 会员中心增加每日调用趋势、额度、收藏夹和未读消息入口。新增耗时筛选、套餐对比、请求预览、故障时长及每日备份校验。详见[运行手册](OPERATIONS.md)。
- v3.8.0 新增海港和星轨主题、五个首页模块的排序和显隐、专题介绍模板及相关接口卡片。公开知识库见 `/knowledge.json`。后台支持批量更新优化任务和快速补齐标题描述。详见[运行手册](OPERATIONS.md)。
- v3.7.0 新增可选每日教程、文档补齐计划、发布日历、旧文复核、关键词排名记录和搜索访问对比。连续推送失败后延长重试间隔，首页与阅读目录同步更新。详见[运行手册](OPERATIONS.md)。
- v3.6.0 将站内搜索词接入教程选题，新增文章相似度提醒、文档分级、长尾词建议和 AI 访问周对比。首页、接口文档及分类专题同步更新。详见[运行手册](OPERATIONS.md)。
- v3.5.0 增加 SEO 与 GEO 运营看板、分引擎收录核对、蜘蛛访问路径、每日体检提醒、批量补齐元数据与 AI 补缺审核。详见[运行手册](OPERATIONS.md)。
- v3.4.0 增加暖笺、极光主题与移动快捷入口设置。首页支持调用统计、增长榜、近期更新、定时公告、目录广告和本机调试记录。收藏夹可重命名或解散。详见[运行手册](OPERATIONS.md)。
- v3.3.0 增加公开状态 JSON、可用率汇总、故障恢复记录、应用管理、Node.js 与 Python SDK 下载及调试耗时导出。支持路由缓存失效与临时避开故障源。详见[运行手册](OPERATIONS.md)。
- v3.2.0 新增 AI 内容中心，支持兼容 Chat Completions 的模型、批量定时生成、人工审核、文案版本恢复和用量统计。默认关闭，使用方法见[运行手册](OPERATIONS.md)。历史版本功能可独立使用。
- v3.1.0 支持按接口批量生成待审核的教程草稿，编辑时查看内链建议与站内相似文章。长尾词可参与目录检索。分类专题聚合关联文章，SEO 数据中心增加搜索趋势、无结果选题和历次体检对比。详见[运行手册](OPERATIONS.md)。
- v3.0.0 新增极简白、星际黑、商务蓝主题。在后台「首页模板」预览桌面和手机布局，调整模块顺序、品牌色、正文字体和圆角后统一保存。升级沿用当前主题。详见[运行手册](OPERATIONS.md)。
- v2.9.0 支持接口试用、30 天独立授权、主密钥按量扣余额、企业套餐预设、消费预警和七日经营明细。新增计费方式默认关闭，见[运行手册](OPERATIONS.md)。
- v2.8.0 新增 IndexNow 独立推送、站点地图分片和增量列表、长尾词内链、专题正文、分享图、AI 访问与来源趋势、内容检查和优化任务。详见[运行手册](OPERATIONS.md)。
- v2.7.0 首页改用服务端分页和目录快照，新增静态资源预压缩、性能监控、速度榜、搜索历史和独立调试窗口。详见[运行手册](OPERATIONS.md)。
- v2.6.0 提供信号主题、专题检索、接口返回示例、FAQ、七日热搜和内容完整度统计。已有主题保持不变。
- v2.5.0 新增教程目录、可复制代码、文章搜索与 Markdown 阅读版，SEO 后台支持按缺失内容筛选和分页。
- v2.4.0 提供 GEO 简答与场景编辑、公开文档索引、Markdown 阅读版和 WebAPI 结构化数据，更新首页、接口、文章和后台模板。
- v2.3.0 增加 SEO 体检、三引擎蜘蛛统计、分类专题与接口独立描述、面包屑、文章定时发布和教程关联。详见[运行手册](OPERATIONS.md)。
- v2.2.0 增加会员运营、注册体验、邀请返佣和海报、到期提醒、积分商品、卡密与账单 CSV、退款申请和转化统计。升级前请阅读 [运行手册](OPERATIONS.md)。
- v2.1.0 增加拼音与首字母搜索、快速匹配、调试记录与参数回填、会员快捷入口和七日失败趋势，同时调整四套瀑布流主题和移动导航。
- v2.0.0 增至 500 项接口，新增分批巡检、跨日退款跟踪、人工复核、按入账日期统计的净收及赠金明细。人工复核默认关闭，升级前请阅读 [运行手册](OPERATIONS.md)。
- v1.9.0 增至 400 项接口，新增每日任务与成长等级、积分兑换会员、首充赠金、套餐折扣、登录设备、支付异常、广告排期、蜘蛛统计与宝塔安装向导。升级前请阅读 [运行手册](OPERATIONS.md)。
- v1.8.0 新增 50 个工具、可切换上游、验证码渠道管理、加密参数、腾讯云短信、投递预算、持久化通知队列、分批瀑布流和后台导航搜索。详见 [运行手册](OPERATIONS.md)。
- v1.7.0 新增阿里云短信、SMTP 邮箱四场景验证设置、50 个本地工具、独立状态页和历史可用率、积分商城、消息提醒、分成榜、菜单样式、文章封面与富文本、账单核对和升级前恢复演练。
- v1.6.0 新增 47 个本地工具、账号收藏和评分榜、自定义会员权益、批量接口管理、站内预警、调用日志筛选与 CSV、文章管理、百度链接推送、支付渠道管理和备份演练与版本检查。详见 OPERATIONS.md。
- v1.5.0 新增 40 个本地工具、分类与排期、公开日志、两款主题及品牌色、连续签到、人工实名审核、密钥权限、实时大屏、接口文档导出和宝塔首次安装脚本。详见 OPERATIONS.md。
- v1.4.0 新增 40 个本地接口、首页推荐和专题、浏览器收藏夹与最近访问、开发者周报、四语言调用示例、会员资料与头像、邮箱验证和找回、三个受限管理员角色、可选的接口自动暂停及恢复。邮件需配置 SMTP，升级前先备份数据库。
- v1.3.0 新增 47 个本地工具、接口次数包、SVIP 权限、开发者分成与提现审核、优惠码、工单、模块排序、主动巡检、SEO 管理与版本维护。收费、巡检、自动备份和在线升级需显式配置。
- v1.2.0 新增开发者投稿、评价与报错审核、签到邀请、排行榜、接口专题及三篇教程。后台可切换首页、导入导出自定义接口、查看健康告警。Redis 与外部通知默认关闭，配置见 OPERATIONS.md。
- v1.1.0 新增独立左侧导航后台、15 个接口、首页专题、随机探索与一键复制。升级前备份旧二进制和 stream.db，先在副本上演练。

百度 SEO 技能本地 check 检查默认站点地图中 511 个页面（包含分类、教程、排行和接口详情）。站点地图 /sitemap.xml，抓取说明 /robots.txt。上线后检查正式域名、反代和更新日期，再决定是否提交。更新内容时同步修改 public.go 的 updated。

Apple Design 审查参考 layout.md › Visual hierarchy 的 “Order content by relative importance.” 和 buttons.md › Best practices 的 “Make buttons easy for people to use.”。先显示搜索与核心数据，操作控件最小高度 44 CSS 像素，窄屏改为单列，支持键盘焦点、深色与减少动画偏好。未做真机或读屏器认证。

设计参考 [聚合数据](https://www.juhe.cn/docs/o1)、[Public APIs](https://github.com/public-apis/public-apis)、[Scalar](https://github.com/scalar/scalar)。数据服务见 [GitHub](https://docs.github.com/en/rest/repos/repos#get-a-repository)、[npm](https://github.com/npm/registry/blob/main/docs/responses/package-metadata.md)、[Frankfurter](https://frankfurter.dev/)。支付协议参考 [易支付](https://pay.yzfpay.com/doc/v1_legacy_api.html)、[支付宝](https://aipay.alipay.com/article/3763)、[微信支付](https://github.com/wechatpay-apiv3/wechatpay-go)。
