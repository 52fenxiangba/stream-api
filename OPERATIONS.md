# 溪流 API 运行与升级手册

## 宝塔部署

1. 使用 Linux amd64 包。把压缩包上传到独立目录，例如 /www/server/stream-api。解压并给 stream-api 文件执行权限。程序目录不能通过静态网站直接下载，使用独立非 root 账号运行，工作目录仅运行账号可写。
2. 在宝塔进程守护器中将工作目录设为 /www/server/stream-api，启动命令设为 /www/server/stream-api/stream-api。首次设置 ADMIN_PASSWORD 为 12 至 128 字节的随机密码，设置 SITE_URL 为实际域名（如 https://api.example.com，无尾斜杠），LISTEN=127.0.0.1:8080。程序自动创建数据库，首次登录后移除启动密码变量。禁止将密钥、备份或含敏感信息的日志上传 Git。
3. 用宝塔创建反代站点，开启 HTTPS。代理到 http://127.0.0.1:8080，透传原 Host 和请求体，禁止代理缓存账户与接口页，设置上传上限至少 5 MiB。仅当本机代理覆盖 X-Real-IP 且上游地址可信时使用 TRUST_LOCAL_PROXY=1。若前面还有 CDN，请在反代层核实来源再传递真实 IP。
4. 访问 /admin/login，用 admin 登录，配置名称、公告、收录、套餐、接口和友链。首页 /，使用指南 /guide，套餐 /plans，会员 /member，赞助 /sponsor。生产环境配置用途、隐私说明及边缘访问频率控制。

## 数据源

默认首页显示 489 项。未配置的 11 项在后台显示待配置，不进入默认目录或站点地图。

| 接口 | 开放条件 |
|---|---|
| dns、title、favicon、ssl | SITE_DOMAINS 为以英文逗号分隔的自管域名，使用小写，不能带协议或端口。授权域名需有可信的 DNS 记录，网关另设出站访问控制。仅读取 HTTPS 首页，不跟随跳转。favicon 返回声明的 HTTPS 图标地址，缺失返回 404。 |
| weather、forecast、air | METEO_KEY 为 Open-Meteo 商业服务密钥。参数是纬度,经度。商用前确认许可和数据归属要求。 |
| geo、icp、phone、oil | 在后台为每一项指定已取得授权的 HTTPS GET 数据源、上游参数、示例与 JSON 字段。phone 仅填写前七位。 |

动态接口采用单参数 GET 适配。先在进程环境 ALLOWED_ENDPOINTS 设置精确的 HTTPS 地址，英文逗号分隔，不含查询串和凭据。例如 https://api.example.org/v1/data 。重启后在后台填写匹配的地址，参数名如 keyword，返回字段路径如 data.name，留空返回整个 JSON。需要 Bearer Token 时设置 UPSTREAM_ 加大写接口 ID，如 UPSTREAM_GEO。只允许面向用户公开的响应结构。不支持任意脚本、复杂签名或多参数映射。新建后可调整权重、分类、会员权限、上下架和 SEO。

GitHub、npm、Frankfurter、Wikipedia、Verisign 等数据源有访问频率和使用条款限制。按需授权后上线。上游成功响应默认缓存 5 或 10 分钟，可调为 0 关闭，单进程最多 512 条、每条小于 64 KiB。仅 GET 与 POST 的文本接口共用缓存，不缓存上传、随机密码及账户内容。图片处理最多并发 3 个。成语、诗句与每日句子为内置小词库。万年历与调休由 lunar-go 提供，按年度核实更新。图片水印支持 ASCII 字符。

## 会员与统计

普通、VIP、SVIP 每日分别限 500、10000、50000 次，每分钟 30、120、300 次，密钥数量 1、3、10。访客按 IP，登录用户按账号，所有密钥共享额度，管理员不限。已处理的失败请求也计入。到期后附加密钥暂停，主密钥保留。调用明细每个自然日最多显示最近 100 条，分别保留 1、7、30 天，每天首次有效接口请求时清理过期记录，汇总另存。会员中心显示近期流水，完整余额流水保存在数据库。后台支持搜索会员、余额分值调整及赠送时长。套餐按同名更新。会员未到期只能续同级。卡密按余额分值或会员天数生成，数据库只存兑换码摘要，下载后及时妥善保存。

## 财务

商户环境变量见 README.md。订单按北京时间倒序，每页 20 笔。支持管理员检查单笔支付结果并补账。易支付传统协议还需设置 EPAY_API 为商户的 HTTPS api.php 地址，查询请求按传统协议包含密钥，须确保网关、代理及日志脱敏。不同易支付服务商返回字段和状态码可能不同。上线前用小额订单确认 PID、平台订单号及两位小数金额格式。

AUTO_RECONCILE=1 后，每十分钟检查最近 24 小时创建的未付款订单及所有适用的待核对退款，每秒最多处理一笔。更早的未支付订单手工查单。本功能不下载日账单，仍须与商户账单对账。今日收款为当日系统确认的总额，未减退款，不是净收入。

ENABLE_REFUNDS=1 后管理员才可输入订单号及验证码发起全额退款。余额不足不能退。提交前冻结原充值金额，未获确认时保留冻结且不会自动重复退款。支付宝和微信可再次查退款状态。易支付返回 code=0 时确认，超时或拒绝时须人工在商户侧核对并处理，不可重复提交。人工解冻前须确认退款确实未发生，记录原因并核对余额。下单、回调、退款、自动核对均需在自己的商户环境中联调。未进行真实交易测试。

## 备份、升级与恢复

1. 先停写并备份。在后台的运营设置下载数据库快照，需要密码和验证码。升级仍建议停服后一并复制 stream.db、程序和环境配置，备份加密存放。备份包含用户信息及密钥。数据库文件勿放到 Web 根目录。
2. 用单独目录复制旧库，关闭真实商户环境变量与自动查单。运行新版，首次启动建立订单索引。检查旧用户、订单、余额、接口权限、统计值和站点地图。迁移不会重写旧订单，也不会根据旧订单再次充值。
3. 正式切换时停掉旧进程，保留工作目录和 stream.db，只替换程序，恢复权限后重启。检查 /、/guide、/sitemap.xml、登录、在线调试与管理员统计。运行实例不能同时打开同一数据库。
4. 如需回滚，先停服并另存当前库，核对切换后的新增交易与卡密。将备份程序及对应的 stream.db 恢复到工作目录，确认权限再启动。不要在发生新交易后直接覆盖数据库。备份恢复采用停服文件替换，不开放在线上传覆盖数据库。

## v1.1.0 后台及新接口

从 /admin/login 登录，/admin 进入概览。左栏按工作台、接口服务、会员与财务、站点与系统分组，手机点左上角菜单。各功能可直接收藏独立地址。

| 页面 | 后台路径 |
|---|---|
| 运营概览 | /admin/overview |
| 接口管理、添加 | /admin/apis、/admin/new |
| 会员、套餐、卡密 | /admin/users、/admin/plans、/admin/cards |
| 订单、流水 | /admin/orders、/admin/finance |
| 友链、站点与公告 | /admin/links、/admin/settings |
| 操作日志、备份 | /admin/audit、/admin/backup |

全部接口沿用 /v1/{id} 和 q 参数，详情路径为 /docs/{id}。新部署默认额外开放以下 15 项。升级前请检查自定义路径重名，旧配置在同 ID 上优先。热门按累计调用排序，最新按目录加入顺序。首页随机探索只在当前筛选结果中跳转，浏览文档不消耗 API 额度。

| 本地处理 | 接口 ID |
|---|---|
| 拼音、繁简、全半角 | pinyin、han、width |
| 农历转公历、球面距离 | lunar、distance |
| 国家地区、国际拨号、货币信息 | country、calling、currency |
| ISBN 校验、RGB 转换 | isbn、rgb |

拼音与繁简转换分别使用 [go-pinyin](https://github.com/mozillazg/go-pinyin) 和 [OpenCC](https://github.com/longbridgeapp/opencc)。地区码使用 [countries](https://github.com/biter777/countries) 的内置数据。多音字与专名仍需人工校对。

| 外部查询 | 接口 ID | 示例 |
|---|---|---|
| [PyPI](https://docs.pypi.org/api/json/) | pypi | flask |
| [Go 公共代理](https://proxy.golang.org/) | gomod | golang.org/x/text。可选 GOMOD_MIRROR=1 在连接失败或 5xx 时改查 [goproxy.cn](https://goproxy.cn/)，默认关闭。只提交公开模块路径。 |
| [npm 周下载](https://github.com/npm/registry/blob/main/docs/download-counts.md) | downloads | vue |
| [GitHub 仓库语言](https://docs.github.com/en/rest/repos/repos#list-repository-languages) | languages | golang/go |
| [Crossref](https://www.crossref.org/documentation/retrieve-metadata/rest-api/) | doi | 10.1038/nature12373 |

外部查询会将参数传递给对应服务，默认缓存 1800 秒。请勿输入内部模块路径、未发布项目名或私密内容。未使用站长令牌，样例可公开调用，商用前须核对各服务的许可、配额以及隐私要求。Go 模块仅支持小写路径，DOI 支持常用格式。界面设计参考 [aa1.cn](https://api.aa1.cn/) 的随机接口、专题和最新列表，以及 [Public APIs](https://github.com/public-apis/public-apis) 和 [中文目录](https://github.com/llf007/public-apis-cn) 的分类思路。未复制站点资源或转发第三方聚合平台接口。

## v1.2.0 升级与运营

1. 停止旧进程，备份旧程序、配置和 stream.db。在副本验证后替换程序，保留工作目录。Linux amd64 解压后执行 chmod +x stream-api。回滚要恢复配套的数据库快照，先核对快照之后的新增订单及回调。
2. 会员登录 /developer 投稿，管理员在 /admin/submissions 核对数据授权、返回字段、参数和示例。先将可信 HTTPS 完整地址加入 ALLOWED_ENDPOINTS 并重启，审核通过才发布。不要在地址中加入密钥。发布前确认开发者愿意公开署名。
3. 在 /admin/transfer 导出自定义接口，按相同 JSON 数组结构一次追加 1 至 50 条。重复或不合法的项目导致整批拒绝。导出文件需妥善保管，不能用于恢复订单或账号。
4. /admin/feedback 审核 1 至 5 星评价。报错单独处理，不对外展示。/admin/appearance 切换首页，/ranking 查看排行。会员签到首日增加 50 次日额度，后续按连续签到规则增加，邀请当日前五位注册用户每位增加 100 次。北京时间零点清零，分钟限额不变，不涉及资金。公开推广前请在网关限制批量注册。
5. /admin/health 每 15 秒刷新，依据已有请求被动统计。连续三次 5xx 触发站内故障告警，200 恢复，4xx 忽略。没有请求就没有新样本。可选 ALERT_WEBHOOK 指定可信 HTTPS 接收地址，在状态变化时 POST JSON。内存队列最多 64 项，满队列、进程退出或发送失败可能丢通知，请以站内记录为准。
6. 可选 REDIS_URL 指定独立缓存实例，例如 redis://127.0.0.1:6379/0。仅用于支持缓存的内置查询，使用受限网络和独立凭据。连接故障时回退本地并暂停访问 Redis 15 秒。账户、订单与额度仍由单进程 bbolt 管理，不能共用库文件启动多个实例。

## v1.3.0 运营手册

### 收费和审核

- /admin/apis 编辑接口，单价按分填写，0 表示不收费。可叠加 VIP 或仅 SVIP。每个接口单独售卖 1、10、100 次包，购买从站内余额扣款，价格变化时需刷新。接口关闭或变更权限前，请处理现有未使用次数。切换免费时保留此前剩余次数。导入导出只传递基础接口配置，新站应先在隔离环境复核权限、单价和分成。
- 调用付费接口需发送 X-API-Key 和 X-Use-Pack: 1。登录用户在线调试时另有确认框。成功才扣一次，不自动从钱包续购。失败请求仍占分钟和每日限额。HTTP 402 表示缺少确认头、未购买或次数已用尽。并发争用时上游可能已经执行，适合无副作用的查询。
- 分成仅限有投稿人记录的接口。按每笔次数包实付金额乘分成比例向下取整到分，默认 0。/member 申请提现时冻结开发者可用收益，/admin/payouts 由管理员二次核对密码。驳回自动退回，通过后按申请编号线下结算，系统不会向银行卡或支付账户转账。发放前人工核对来源、退款、卡密、关联账号和重复付款，另存付款凭证。
- /admin/promos 设置会员优惠码，公开展示于套餐与会员页，每人每码限一次，不叠加，至少实付 1 分，有效期至北京时间截止日结束。原有卡密仍在 /admin/cards 管理。/admin/support 发送站内消息、答复工单。会员可查看各自的处理记录。
- /admin/appearance 可拖动热门、最新、社区入口，手机或键盘使用上下按钮，输入验证码保存。/admin/seo 单独设置标题、关键词和排除收录，适用范围为已开放的详情页。

### 巡检和备份

- /admin/health 最多勾选 100 项，每轮最多 10 项，默认关闭。进程启动及每轮结束 5 分钟后直接执行样例，跳过上传、IP、缺失配置、已关闭接口和维护期。不会扣用户次数、计入请求榜单或走应用缓存。外部接口会消耗上游配额。七日图按当日全部巡检请求的 HTTP 200 占比计算，刷新页面更新。4xx 记录样例告警，5xx 与实际调用共享故障判断。
- AUTO_BACKUP=1 启动后保存当日快照，随后按巡检循环检查日期，工作目录 backups 下保留最近七个日备份。手动快照及升级前备份单独保留，需自行清理、加密并异地保存。数据库包含敏感数据，备份目录禁止对外提供静态访问。

### Linux amd64 可选在线更新

1. 使用独立服务账号，确保应用和备份目录仅该账号可写，文件系统支持硬链接。提供可信 HTTPS 直链 UPGRADE_URL 指向解压后的 stream-api 二进制，不接受 ZIP 或跳转。在可信设备计算二进制 SHA-256，写入服务环境 UPGRADE_SHA256。它与压缩包校验值不同。设置 ALLOW_UPGRADE=1 并重启。后台不能修改下载地址和摘要。
2. /admin/backup 先手动备份并核对恢复方案。管理员密码与验证码确认后下载，限制 100 MiB，检查摘要及 ELF 架构，生成数据库快照，保留一个 .previous 版本再替换。用进程管理器重启并检查首页、订单、调用计数。清除更新变量避免重复安装。
3. 需要回滚时保留 ALLOW_UPGRADE=1，在相同目录执行恢复并重启。回滚只切换可执行文件。若新版本无法启动，请停服后从备份手动恢复。存在数据库格式变化时只在核对交易后使用配套快照，避免覆盖最新订单。

### 新增本地接口


#### 文本整理

- /v1/reverse 倒序文本
- /v1/spaces 合并空白
- /v1/lines 清理空行
- /v1/numbers 提取数字
- /v1/hanonly 提取汉字
- /v1/freq 字符频次
- /v1/palindrome 回文判断
- /v1/mask 文本脱敏
- /v1/initial 英文缩写
- /v1/snake 蛇形命名
- /v1/camel 驼峰命名
- /v1/nfc Unicode规范化

#### 编码转换

- /v1/unhtml HTML实体还原
- /v1/jsonquote JSON字符串转义
- /v1/jsontext JSON字符串还原
- /v1/b64url URL安全编码
- /v1/unb64url URL安全解码
- /v1/binary 文本转二进制
- /v1/unbinary 二进制转文本
- /v1/codepoints 字符码点
- /v1/rot ROT13轮换
- /v1/sha384 SHA384摘要
- /v1/adler Adler32校验

#### 开发工具

- /v1/jsonkeys JSON字段目录
- /v1/jsonlines JSON行转数组
- /v1/csv CSV转表格
- /v1/tocsv 表格转CSV
- /v1/query 查询参数解析
- /v1/urlparts 网址结构分析
- /v1/pathclean 路径规范化
- /v1/mime 文件类型查询
- /v1/duration 时长换算
- /v1/goversion Go版本比较

#### 日期工具

- /v1/weekday 星期查询
- /v1/week ISO周序
- /v1/ordinal 年内日序
- /v1/monthdays 月份天数
- /v1/dategap 日期间隔
- /v1/dateadd 日期推算
- /v1/quarter 季度查询

#### 数学计算

- /v1/stats 数列统计
- /v1/gcd 最大公约数
- /v1/fraction 分数约简
- /v1/prime 素数判断
- /v1/factorial 阶乘计算
- /v1/temperature 温度转换
- /v1/aspect 宽高比约简

## v1.4.0 功能设置

### v1.7.0 验证码设置

图形验证码继续保留。新增短信和邮箱验证默认关闭，渠道参数不完整时无法选用。旧版按 SMTP_HOST 自动要求邮箱验证的逻辑已移除。已有站点升级时如需延续邮箱验证，请在恢复对外访问前到 /admin/auth 选择注册和找回密码的邮箱渠道。

1. 在服务运行环境提供所需参数，只配置实际使用的渠道。请勿将凭据写入源码、网页、示例文件或 Git。更新环境后重启服务。
2. 进入 /member 的账号验证，选择绑定邮箱或手机，通过验证码和当前密码确认。绑定仅可进行一次。准备启用后台登录验证时，所有后台账号需提前绑定对应渠道。
3. 打开 /admin/auth 的「验证码设置」。后台登录、用户登录、用户注册、找回密码四项分别选择关闭、阿里云短信或 SMTP 邮箱。输入主管理员密码和图形验证码保存。页面显示参数是否齐全，不能确认服务商已通过审核或短信已经送达。
4. 保留当前管理员会话，在另一个浏览器测试接收及登录。计划停用服务时，先关闭对应操作再移除环境参数。已开启验证后如果服务故障或凭据被移除，验证不会自动放行，需恢复参数或在有效管理会话中关闭。
5. 普通账号登录先验证用户名与密码，发送至已绑定渠道。未绑定所选渠道时需在两步表单填入相同联系方式，验证成功完成首次绑定。后台不允许首次登录自行指定接收人。找回密码仅限已绑定且未停用的普通用户，重置后旧会话和全部旧 API 密钥作废。

| 渠道 | 服务环境变量 | 用途 |
|---|---|---|
| 阿里云短信 | ALIBABA_CLOUD_ACCESS_KEY_ID、ALIBABA_CLOUD_ACCESS_KEY_SECRET | 请使用只允许发送短信的专用 RAM 身份 |
| 阿里云短信 | ALI_SMS_SIGN、ALI_SMS_TEMPLATE | 审核通过的签名名称与验证码模板 CODE，模板变量为 `code`。适用中国大陆 11 位手机号 |
| 邮箱 | SMTP_HOST、SMTP_USER、SMTP_PASS | 主机名、账号和授权码，使用 465 端口隐式 TLS 及 SMTP PLAIN |
| 邮箱 | SMTP_FROM | 可选发件地址。账号不是有效邮箱时需要填写 |

阿里云接入参考 [SendSms](https://help.aliyun.com/zh/sms/developer-reference/api-dysmsapi-2017-05-25-sendsms) 和 [ACS3 签名机制](https://help.aliyun.com/zh/sdk/product-overview/v3-request-structure-and-signature)。短信发送可能产生费用，不自动重试。建议同时配置服务商侧发送限额、费用提醒和可信代理。

验证码为 6 位数字，默认 5 分钟内有效，校验最多 5 次，一次使用，按用途和接收人隔离。重启后清空。发送前需图形验证码，IP 和接收人分别按五分钟固定窗口限制五次，有效验证码发出后一分钟内不能重复请求同一用途。

- /member 可上传不超过 400 KiB、400 万像素的 PNG 或 JPEG，居中裁剪为 96×96 PNG，也可用字符头像。昵称、简介用于个人空间，投稿仍公开账号名。

### 受限后台

主管理员在 /admin/staff 输入自己的密码、验证码，并为已有账号指定一个角色。更改角色使目标账号旧会话失效。工作人员使用 /admin/login 登录，撤销权限后使用普通登录。管理权限按独立页面和操作校验，授予角色不会附送会员等级。

| 角色 | 页面 | 能力 |
|---|---|---|
| 监控员 | /admin/health | 查看接口运行状态、趋势和告警，不能修改巡检 |
| 客服 | /admin/support | 回复非提现工单、发送站内消息 |
| 审核员 | /admin/feedback | 审核评价及处理反馈，不可审核接口投稿 |

### 巡检、首页和开发者控制台

- 主管理员在服务监控勾选巡检对象，再选自动保护并保存。只有所选接口连续三次 5xx 后暂停用户调用，返回 HTTP 503，暂停期间不扣配额或次数。自动巡检不受此限制，成功返回 200 后恢复。4xx 不计入连续故障，也不解除故障。取消自动保护或移出巡检范围可手动解除。开启时会沿用已有失败计数，请先核对样例。原先手动停用、站点维护和缺少数据源仍单独生效。
- 精品推荐优先采用后台勾选推荐的接口，最多四项。热门排行按累计调用排序，专题精选直达教程。目录星标后进入已收藏，可按搜索结果批量移入命名收藏夹。最近访问保留最近 24 个接口文档，可清除。v1.5 及更早版本收藏数据仅保存在当前浏览器，按账号或访客分开，旧版无账号区分的星标在访客视图中保留。共享设备请清理站点数据。
- /developer 显示个人近 7 天调用、失败数、购买会员与次数包消费、投稿分成及已发布接口。按北京时间自然日记录，自本版起累计，不回填历史。已发布接口显示全站累计数据。消费记录不含充值及退款冻结。
- 每个详情页保留 cURL 示例，增加 PHP 7+（cURL）、Python 3.6+、Java 11+ 和 Go 示例。上传示例运行目录需有 image.png。按需替换 YOUR_KEY，付费调用会消耗次数。切勿把真实密钥提交到版本库。

### 新增 40 个本地接口


#### 文本整理

- /v1/words 词频统计
- /v1/sentences 中文分句
- /v1/numberlines 文本加行号
- /v1/duplicates 重复行查找
- /v1/indent 清除公共缩进
- /v1/acronyms 大写缩写提取
- /v1/punct 去除标点
- /v1/normalize 换行符标准化
- /v1/wordwrap 定宽折行
- /v1/charclass 字符分类统计

#### 开发工具

- /v1/jsonarray JSON数组统计
- /v1/jsonmerge JSON对象合并
- /v1/jsonsort JSON键排序
- /v1/transpose 矩阵转置
- /v1/csvhead CSV表头检查
- /v1/urljoin 相对地址解析
- /v1/querybuild 查询串生成
- /v1/fileparts 文件名拆分
- /v1/glob 路径通配匹配
- /v1/httpstatus HTTP状态码

#### 编码转换

- /v1/base36 整数转36进制
- /v1/unbase36 解析36进制
- /v1/ascii85 Ascii85编码
- /v1/unascii85 Ascii85解码
- /v1/sha3 SHA3摘要
- /v1/crc64 CRC64校验
- /v1/utf16 UTF16码元
- /v1/pathescape 路径段编码

#### 日期工具

- /v1/leap 闰年判断
- /v1/weekend 周末判断
- /v1/monthrange 月份起止日
- /v1/weekrange 周起止日
- /v1/rfcdate 时间转UTC
- /v1/millis 毫秒时间戳

#### 数学计算

- /v1/lcm 最小公倍数
- /v1/fibonacci 斐波那契数
- /v1/choose 组合数
- /v1/variance 总体方差
- /v1/dot 向量点积
- /v1/hypot 直角三角形斜边

## v1.5.0 首次安装与升级

### 宝塔 Linux amd64 新站

从可信渠道取得 Linux amd64 ZIP 并核对发布的 SHA-256，上传至非网站根目录的临时目录解压。不要直接解压到 /www/server/stream-api。安装脚本和包内的 stream-api.sha256 必须同目录。包内哈希用于发现文件损坏，无法代替独立校验整个发布包。

```bash
bash install.sh --check
bash install.sh https://api.example.com
systemctl status stream-api.service
```

- 第二条命令以 root 运行，替换为实际 HTTPS 域名。端口占用时两条命令均加前缀 STREAM_PORT=18888。依赖 systemd、宝塔 /www/server/panel、ss、curl、openssl 和基础 Linux 命令。发现已有安装目录、服务文件或同名用户时退出。
- 脚本创建独立低权限账号 stream-api，二进制在 /www/server/stream-api，工作目录为其 data 子目录。数据库在 data/stream.db，备份在 data/backups。服务配置为 service.env，默认启用自动备份。
- 在宝塔创建 HTTPS 站点并反向代理至 127.0.0.1 的选定端口。脚本不更改现有站点、防火墙、证书和反代，不要再用进程守护器重复启动。用 root 读取 /www/server/stream-api/initial.env 获取初始 admin 密码，登录确认并妥善保存后清空该文件并重启服务。任何环境文件均不得对外开放。
- 脚本安装的程序目录只允许 root 修改，站内在线换版不可用。升级时请停服、备份程序和完整数据目录、替换二进制并保持 root:stream-api 和 0750 权限，重启核对订单与调用。已有守护器安装请保持原工作目录及启动方式，避免加载空库。

### 运营入口

| 页面 | 操作 |
|---|---|
| /admin/apis 和 /admin/new | 按北京时间填写上架与下架时间，开始时刻计入、结束时刻排除，留空表示不限。手动停用优先。日程同时限制公开页面、网关、购买、巡检、站点地图与开发文档导出。更新日志公开显示，保留最近 100 条。 |
| /admin/groups | 新建、重命名、为分类配置图标和权重，非空分类不可删除。重命名同步修改接口分类及分类链接，请及时更新外链。 |
| /admin/appearance | 溪流、墨蓝、松林、霞光四种布局或配色，可用取色器预览主色，勾选自定义并保存。前台会按明暗模式混色以提升可读性。 |
| /admin/live | 主管理员每 10 秒获取今日请求及非 200 响应数、最近 15 分钟计入统计的调用和今日地区分布。分钟和地区数据从升级后开始记录。 |
| /developer 和 /admin/verification | 开发者同意后提交真实姓名，按申请编号联系站点在线下核对。主管理员核实本人、输入密码与验证码后通过或驳回。结论写入站内消息，清除当前申请记录的姓名。待审姓名保存在数据库，历史快照可能保留。请控制备份访问与留存，不要在反馈中记录证件信息。该流程不会自动验证证件，也不自动开放提现。 |
| /member | 连续签到首日 50 次、每日递增 10 次、上限 110 次，中断重置。额度北京时间零点清零，月历按当月日期显示。升级前没有完整签到历史，从新版本开始累计。 |

### 密钥和地区

- 每把启用的密钥可以单独设置精确 IPv4、IPv6、CIDR 和接口 ID。两个条件都需满足，每栏留空表示该项不限。主密钥轮换、密码重置继承其范围。违规请求 HTTP 403，进入计费和配额预留前拒绝。规则约束携带该密钥的请求，公开接口仍可匿名访问，网页登录另按账号权限执行。
- 仅在服务只监听本机、可信反代覆盖 X-Real-IP 后设置 TRUST_LOCAL_PROXY=1。IP 白名单需要使用实际访问源。启用前先核实反代配置。
- 默认地区显示未知。已有可信地区数据时设置 TRUST_REGION=1，由本机反代覆盖 X-Region-Code 为 CN、CN-GD 等代码，不能直接透传客户端同名头。地区统计仅保存计数，无外部 IP 定位请求。未启用时不会尝试推断真实位置。

### 开发文档导出

在 /guide 下载 /apis.md、/openapi.json 或 /postman.json。采用 [OpenAPI 3.0.3](https://spec.openapis.org/oas/v3.0.3.html) 和 [Postman Collection 2.1](https://schema.postman.com/json/collection/v2.1.0/docs/index.html)。只导出已开放且允许收录的接口，不含上游地址或实际用户密钥。Postman 导入后设置 baseUrl、apiKey，图片请求手动选 file。付费请求会使用次数包，批量运行前先检查。CSV 和 Markdown 工具会保留原始文本，打开不可信内容前按纯文本处理。

### 新增 40 项

#### 单位换算

- /v1/lengthunit 长度换算（m、km、cm、mm、ft、in、mi）
- /v1/areaunit 面积换算（m2、km2、ha、acre、ft2）
- /v1/volumeunit 容积换算（L、mL、m3、usgal）
- /v1/massunit 质量换算（kg、g、mg、t、lb、oz）
- /v1/speedunit 速度换算（m/s、km/h、mph、knot）
- /v1/pressureunit 压强换算（Pa、kPa、bar、atm、psi）
- /v1/energyunit 能量换算（J、kJ、Wh、kWh、kcal）
- /v1/powerunit 功率换算（W、kW、MW、mW）
- /v1/angleunit 角度换算（deg、rad、turn、grad）
- /v1/storageunit 存储容量（B、bit、KB、MB、GB、KiB、MiB、GiB）
- /v1/bitrate 传输速率（Mbps、bps、Kbps、Gbps、MB/s、MiB/s）
- /v1/frequency 频率换算（Hz、kHz、MHz、GHz、rpm）
- /v1/timeunit 时间单位（s、ms、min、h、d、week）
- /v1/density 密度换算（kg/m3、g/cm3、g/L、lb/ft3）
- /v1/forceunit 力的单位（N、kN、mN、dyn、kgf）
- /v1/typography 印刷尺寸（px、pt、in、mm、cm）

#### 数学计算

- /v1/circle 圆形计算
- /v1/triangle 三角形面积
- /v1/quadratic 二次方程
- /v1/percent 百分比变化
- /v1/weighted 加权平均
- /v1/cumsum 累计求和
- /v1/delta 相邻差分
- /v1/moving 滑动平均
- /v1/roman 罗马数字
- /v1/factors 质因数分解

#### 开发工具

- /v1/jsonpath JSON路径取值
- /v1/jsonflat JSON对象展开
- /v1/jsoncsv 记录转CSV
- /v1/csvjson CSV转记录
- /v1/ndjson 数组转JSON行
- /v1/listchunk 数组分块
- /v1/markdown Markdown表格
- /v1/mimeparts 媒体类型解析
- /v1/maildate 邮件日期解析

#### 文本整理

- /v1/slugcn 拼音短链接
- /v1/hanratio 汉字占比
- /v1/intersect 行交集
- /v1/shuffle 随机打乱
- /v1/linefilter 关键词筛行

## v1.6.0 运营功能

- 备份 stream.db、环境文件和旧程序后，在副本上试运行。内置接口从 203 增至 250。若旧站投稿或代理 ID 与下列新增 ID 相同，已有定义优先，升级前检查同名条目。
- /admin/bulk 支持按名称、分类和 ID 筛选，选中后可以统一启停、调价或迁移分类。筛选不会清空已选项，提交前核对总数。调价单位为分，0 表示停止按次收费。启用仍受开放时间和数据源配置限制。
- /admin/plans 填入等级名才会采用自定义日限额、分钟限额、密钥数和日志天数。SVIP 勾选决定能否访问专属接口。购买时保存权益快照。未到期只能续费相同权限和权益的套餐，标准卡密不能续自定义等级。
- /member → 账户明细支持站内信预警。余额从阈值上方降至阈值或以下时提醒，每日剩余次数首次降到设定值以下或相等时提醒，当天最多一次。调用日志按接口 ID、状态码前缀、日期筛选，CSV 只导出当前账号的匹配记录，每天最多保留最近 100 条。
- 首页星标和详情页收藏需登录并输入验证码才计入账号收藏榜。访客星标、收藏夹分组和最近访问保留在浏览器，旧版浏览器星标不会自动上传。/ranking 只显示可用接口，评分榜只统计已公开评分。
- /admin/posts 编辑资讯和纯文本教程。短址保存后固定，勾选发布才进入 /posts 和站点地图，取消后转回草稿。编辑冲突时重新打开。
- /admin/baidu 默认关闭。确认公开域名和搜索平台站点匹配后配置 HTTPS SITE_URL、BAIDU_TOKEN 并开启开关。维护任务每五分钟最多提交 10 条待处理链接。仅整批确认成功才记入提交时间，部分确认时整批保留，可能重复提交。连续失败时先停用并核对站点、令牌和剩余配额。收录标记需要人工核实。参阅[百度普通收录手册](https://ziyuan.baidu.com/college/courseinfo?id=267&page=2)。
- /admin/channels 可调整渠道展示名称、暂停新订单以及设置 1 至 10000 元之间的整数区间。沿用服务端商户配置，回调验签不受开关影响。启用前先完成商户联调。
- /admin/backup 列出 backups 目录的快照。使用管理员密码和验证码在临时副本检查 bbolt 结构、JSON、账户和订单，不覆盖现网，不替代完整停机恢复测试。临时目录需有足够空间。检查版本读取原 GitHub 仓库前 100 个标签，私有仓库可在服务器设置仅有该仓库读取权限的 STREAM_GITHUB_TOKEN。只比较正式版本，不自动下载安装。

### 47 个新增接口

| 接口 | 名称 | q 示例 |
|---|---|---|
| /v1/rms | 均方根 | 3,1,2,3 |
| /v1/geomean | 几何平均 | 3,1,2,3 |
| /v1/harmonic | 调和平均 | 3,1,2,3 |
| /v1/mode | 众数 | 3,1,2,3 |
| /v1/normalize01 | 归一化 | 3,1,2,3 |
| /v1/zscore | 标准分数 | 3,1,2,3 |
| /v1/ranknum | 数值排名 | 3,1,2,3 |
| /v1/runningmax | 滚动最高值 | 3,1,2,3 |
| /v1/drawdown | 最大回撤 | 3,1,2,3 |
| /v1/change | 逐项变化率 | 3,1,2,3 |
| /v1/quartiles | 四分位数 | 3,1,2,3 |
| /v1/mad | 中位绝对偏差 | 3,1,2,3 |
| /v1/rect | 矩形参数 | 3,4 |
| /v1/ellipse | 椭圆面积 | 3,4 |
| /v1/sphere | 球体参数 | 3 |
| /v1/cylinder | 圆柱参数 | 3,4 |
| /v1/cone | 圆锥参数 | 3,4 |
| /v1/cuboid | 长方体参数 | 3,4,5 |
| /v1/trapezoid | 梯形面积 | 3,4,5 |
| /v1/yearrange | 年度区间 | 2026-12-15 |
| /v1/quarterrange | 季度区间 | 2026-12-15 |
| /v1/nextwork | 下一工作日 | 2026-12-15 |
| /v1/prevwork | 上一工作日 | 2026-12-15 |
| /v1/monthgrid | 月历矩阵 | 2026-12-15 |
| /v1/yearleft | 年内剩余天数 | 2026-12-15 |
| /v1/monthwork | 月内工作日 | 2026-12-15 |
| /v1/epochday | 纪元日数 | 2026-12-15 |
| /v1/utf8bytes | 字节明细 | 溪流 API 123 |
| /v1/bytefreq | 字节分布 | 溪流 API 123 |
| /v1/runlength | 游程编码 | aaabb中中 |
| /v1/bigrams | 字符二元组 | 溪流 API 123 |
| /v1/trigrams | 字符三元组 | 溪流 API 123 |
| /v1/swapcase | 大小写反转 | 溪流 API 123 |
| /v1/stripmarks | 去除音标 | café |
| /v1/nfkc | 兼容规范化 | ①ＡＰＩ |
| /v1/linebytes | 行字节数 | 溪流 API 123 |
| /v1/dedupchars | 字符去重 | 溪流 API 123 |
| /v1/invis | 隐藏字符检查 | 溪流 API 123 |
| /v1/runesort | 码点排序 | 溪流 API 123 |
| /v1/invertcolor | 颜色反相 | #007876 |
| /v1/graycolor | 灰度颜色 | #007876 |
| /v1/colorlight | 浅色混合 | #007876 |
| /v1/colordark | 深色混合 | #007876 |
| /v1/websafe | 网页安全色 | #007876 |
| /v1/cmyk | 印刷色转换 | #007876 |
| /v1/contrast | 黑白文字对比 | #007876 |
| /v1/rgbint | 颜色整数 | #007876 |

## v1.7.0 运营更新

- /status 独立状态页按接口展示近 14 天采样记录。统计实际请求和巡检观察到的 HTTP 200 与 5xx。没有采样的日期以横线表示。该比率不代表全天持续探测或服务承诺。
- /member 每次成功签到额外获得 10 积分，可用 10 分兑换当天 100 次调用，或 40 分兑换 500 次。兑换额度于北京时间零点失效，未消费积分保留。历史签到不补发。
- 消息中心可标记全部已读。完成邮箱绑定后可选择在首条未读消息到达时接收通用邮件提醒。v1.8.0 起提醒队列持久化，邮件投递失败时站内记录仍保留。分成排行榜默认不公开，仅展示主动同意的开发者从本版起累计的分成和账号名。
- /admin/menu 修改左侧菜单配色和各项图标。/admin/posts 支持一张封面图和轻量富文本编辑，使用标题、粗体、引用及列表工具栏。封面限制 PNG 或 JPEG 400 KiB、400 万像素，保存时重新编码。正文中的 HTML 作为普通文本展示。
- /admin/reports 按订单创建日汇总三渠道收款、已退款和净额。按该日期和渠道筛选商户账单中已付款的原支付，包含后续发生退款的订单。整理成 UTF-8 CSV，不带表头，每行依次是本站订单号、渠道流水号、金额（整数分），上限 400 KiB。核对结果记录匹配数、异常数和前十项异常。不会自动补款、退款或修改订单。
- /admin/backup 检查仓库标签。执行升级或回滚时，在替换程序前对新建快照进行临时副本恢复演练，检查未通过会中止。仍需维护独立备份，使用可信下载地址和 SHA256。
- 从 v1.6.0 升级前核对自定义接口 ID 与新目录是否冲突。已有定义继续优先。

### 本版新增 50 个接口

| 接口 | 名称 | q 示例 |
|---|---|---|
| /v1/voltage | 电压换算 | 1,V |
| /v1/current | 电流换算 | 1,A |
| /v1/resistance | 电阻换算 | 1,ohm |
| /v1/capacity | 电容量换算 | 1,F |
| /v1/inductance | 电感换算 | 1,H |
| /v1/charge | 电荷量换算 | 1,C |
| /v1/conductance | 电导换算 | 1,S |
| /v1/flux | 磁通量换算 | 1,Wb |
| /v1/tesla | 磁感应强度换算 | 1,T |
| /v1/lux | 照度换算 | 1,lx |
| /v1/acceleration | 加速度换算 | 1,m/s2 |
| /v1/torque | 扭矩换算 | 1,Nm |
| /v1/flowrate | 体积流量换算 | 1,L/s |
| /v1/massflow | 质量流量换算 | 1,kg/s |
| /v1/viscosity | 动力黏度换算 | 1,Pa.s |
| /v1/kinematic | 运动黏度换算 | 1,m2/s |
| /v1/rainfall | 降雨强度换算 | 1,mm/h |
| /v1/resolution | 打印分辨率换算 | 1,dpi |
| /v1/solidangle | 立体角换算 | 1,sr |
| /v1/rotation | 角速度换算 | 1,rad/s |
| /v1/sortlength | 按长度排序 | 溪流 API\n中文\n\n中文 |
| /v1/revlines | 倒序行 | 溪流 API\n中文\n\n中文 |
| /v1/trimlines | 行首尾清理 | 溪流 API\n中文\n\n中文 |
| /v1/blankcount | 空行统计 | 溪流 API\n中文\n\n中文 |
| /v1/longest | 最长行 | 溪流 API\n中文\n\n中文 |
| /v1/singleton | 唯一出现行 | 溪流 API\n中文\n\n中文 |
| /v1/linecounts | 行频次表 | 溪流 API\n中文\n\n中文 |
| /v1/lineescape | JSON行转义 | 溪流 API\n中文\n\n中文 |
| /v1/bullet | 无序列表 | 溪流 API\n中文\n\n中文 |
| /v1/checklist | 任务清单 | 溪流 API\n中文\n\n中文 |
| /v1/linehash | 逐行摘要 | 溪流 API\n中文\n\n中文 |
| /v1/linewords | 行词数 | 溪流 API\n中文\n\n中文 |
| /v1/jsonvalues | 对象值列表 | {"App":"溪流","count":2,"memo":null} |
| /v1/jsonpairs | 对象键值对 | {"App":"溪流","count":2,"memo":null} |
| /v1/jsoninvert | 反转键值 | {"a":"x","b":"x"} |
| /v1/jsonomit | 去空字段 | {"App":"溪流","count":2,"memo":null} |
| /v1/jsonrename | 键名小写 | {"App":"溪流","count":2,"memo":null} |
| /v1/jsonselect | 字符串字段 | {"App":"溪流","count":2,"memo":null} |
| /v1/jsonquery | 查询串解析表 | a=1&a=2&b=3 |
| /v1/jsonkinds | 字段类型表 | {"App":"溪流","count":2,"memo":null} |
| /v1/abssum | 绝对值之和 | 1,-2,3,0,4 |
| /v1/cumavg | 累积均值 | 1,-2,3,0,4 |
| /v1/posneg | 正负值分布 | 1,-2,3,0,4 |
| /v1/maxsub | 最大连续和 | 1,-2,3,0,4 |
| /v1/peaks | 局部峰值 | 1,-2,3,0,4 |
| /v1/valleys | 局部谷值 | 1,-2,3,0,4 |
| /v1/softmax | 概率归一化 | 1,-2,3,0,4 |
| /v1/unitvector | 单位向量 | 1,-2,3,0,4 |
| /v1/autodiff | 二阶差分 | 1,-2,3,0,4 |
| /v1/ranksum | 顺序逆序对 | 1,-2,3,0,4 |

## v1.8.0 升级与配置

先备份旧程序、数据库和服务环境。旧版环境变量继续生效，升级不会主动开启附加验证码。仅在使用后台加密参数时需要配置主密钥。

### 验证码渠道

- /admin/delivery 管理投递策略，/admin/auth 分别选择后台登录、用户登录、注册和找回方式。阿里云和腾讯云手动切换，单次请求只交给一家，避免双发。腾讯云使用 TC_SECRET_ID、TC_SECRET_KEY、TC_SMS_APP、TC_SMS_SIGN、TC_SMS_TEMPLATE，短信模板应只有一个验证码参数。参阅[腾讯云 SendSms](https://cloud.tencent.com/document/api/382/55981)与[签名方法 v3](https://cloud.tencent.com/document/api/382/52072)。
- 启用后台录入时，生成独立的 32 字节随机值并以标准 Base64 写入服务环境变量 STREAM_CONFIG_KEY。可在可信主机使用 `openssl rand -base64 32` 生成。单独备份，不要上传 Git。SMTP 主机需匹配服务器 SMTP_HOST 或逗号分隔的 SMTP_ALLOWED_HOSTS。每次完整提交一组渠道参数，保存后优先使用数据库的 AES-256-GCM 加密值，不回显。密钥丢失或错误会阻止启动，恢复时必须配套原密钥。
- 默认短信每天最多 500 次，预算为 0 表示不按预计费用限制。按配置的每条价格和请求次数预扣当日预计费用，失败和测试请求也计入，实际费用以运营商为准。投递记录最多 100 条，不记录验证码或收件人。测试按钮需要主管理员密码、图形验证码以及已绑定的接收方式。测试码不能登录。
- 默认有效期 5 分钟，可选 1 到 10 分钟。邮件模板保留 {code} 与 {minutes}。短信模板请在服务商侧保持一致。站内信通知先持久化，再异步发送，失败后约 1、5、15 分钟重试，最多共 4 次。标记已读可取消等待中的提醒。验证码本身不自动重发。
- 请先在测试环境核对模板、限额与接收情况，保留可用会话到验证完成。不要在登录验证生效期间删除渠道密钥。

### 数据源管理

- /admin/sources 支持已有自定义代理和 4 个可配置数据源。主源及最多两个备用源均需加入服务器 ALLOWED_ENDPOINTS，使用 HTTPS 完整地址，各自填写查询参数和 JSON 点分字段路径。主源密钥使用 UPSTREAM_<大写接口ID>，备用源分别使用同名前缀加 _BACKUP1、_BACKUP2。导入导出原有接口清单仅含主源，完整路由保存在数据库快照中。
- 按主源、备用 1、备用 2 的顺序尝试。单源超时 1 至 6 秒，重试 0 或 1 次，合计等待上限 12 秒。404 直接返回，429 跳过本源重试。成功率和平均耗时按进程启动以来的实际请求计算，重启清空。缓存按接口及路由区分，TTL 为 0 时关闭。失效暂停与恢复仍由 /admin/health 的巡检设置控制。
- history 在两个维基源不可用时尝试 [Muffinlabs](https://history.muffinlabs.com/)。备用结果保留年份和文本并附来源及 [CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/) 许可。全部源失败时，仅在有同一日期的本地已过期缓存且过期不足七天时返回带 stale 标记的记录。缓存重启、逐出、响应过大时可能无记录。
- 首页每次追加 36 张卡片，搜索、排序和随机选择覆盖完整目录。原始 HTML 仍包含全部公开接口。手机底部可切换主要页面，桌面按 / 定位搜索。最近访问推荐在本机计算，后台菜单可以折叠和搜索，最近六个页面可通过标签切换。

### 本版新增 50 个接口

| 接口 | 名称 | q 示例 |
|---|---|---|
| /v1/imginfo | 图片尺寸 | 上传图片，q 留空 |
| /v1/rotate90 | 顺时针旋转 | 上传图片，q 留空 |
| /v1/rotate180 | 图片倒转 | 上传图片，q 留空 |
| /v1/flipx | 水平镜像 | 上传图片，q 留空 |
| /v1/flipy | 垂直镜像 | 上传图片，q 留空 |
| /v1/grayscale | 灰度图片 | 上传图片，q 留空 |
| /v1/negative | 图片底片 | 上传图片，q 留空 |
| /v1/square | 方形裁剪 | 上传图片，q 留空 |
| /v1/seotitle | 网页标题 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seometa | 页面描述 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seoheads | 标题层级 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seoalt | 图片替代文本 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seolinks | 页面链接 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seocanonical | 规范网址 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seolang | 多语言链接 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seorobots | 爬虫指令 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seoog | 分享卡片 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/seojsonld | 结构化数据 | <title>溪流</title><h1>文档</h1><img src="a.png"> |
| /v1/cnpunct | 中文标点 | 春天，溪流123。 |
| /v1/enpunct | 英文标点 | 春天，溪流123。 |
| /v1/cnspace | 中英排版 | 春天，溪流123。 |
| /v1/cnblocks | 连续汉字段 | 春天，溪流123。 |
| /v1/cnquotes | 中文引号提取 | “山水”如画 |
| /v1/cnmoney | 中文大写数字 | 2026 |
| /v1/cnbrackets | 中文书名提取 | 《春天》与《溪流》 |
| /v1/cnlines | 中文断行 | 春天，溪流123。 |
| /v1/splitbill | 均摊计算 | 100,3 |
| /v1/pace | 平均配速 | 5,25 |
| /v1/arrive | 行程耗时 | 90,60 |
| /v1/fuel | 百公里油耗 | 500,35 |
| /v1/electricity | 电器耗电量 | 800,2 |
| /v1/tiles | 地砖数量 | 12,3 |
| /v1/ppi | 屏幕像素密度 | 1920,1080,24 |
| /v1/printsize | 照片打印尺寸 | 1800,1200,300 |
| /v1/nextmonth | 下月区间 | 2026-12-15 |
| /v1/prevmonth | 上月区间 | 2026-12-15 |
| /v1/season | 北半球季节 | 2026-12-15 |
| /v1/monthleft | 月末倒数 | 2026-12-15 |
| /v1/weekleft | 本周倒数 | 2026-12-15 |
| /v1/weekordinal | 月内周次 | 2026-12-15 |
| /v1/yearprogress | 年度进度 | 2026-12-15 |
| /v1/quarterday | 季内序号 | 2026-12-15 |
| /v1/gzip64 | 文本压缩 | 你好 |
| /v1/fnv64 | 文本哈希 | 你好 |
| /v1/jsondepth | JSON深度 | {"a":[1]} |
| /v1/jsonleaves | JSON叶子计数 | [1,2] |
| /v1/jsonstrings | JSON字符串提取 | ["hi",2] |
| /v1/csvshape | 表格尺寸 | a,b,c |
| /v1/urlresolve | 相对链接解析 | https://example.org/a/,../b |
| /v1/pathdecode | 路径解码 | a%20b+c |

## v1.9.0 升级与使用

升级前备份程序、配置和 stream.db，先用副本启动。首次启动会扫描历史充值订单，已成功支付的账号（含已退款订单）不会再次获得首充。大型库请预留迁移时间。旧版无法识别赠金，开启营销后不要直接换回旧程序，回退前应先停单、核对新增交易与快照。

- 会员中心按北京时间统计当日成功调用。1、5、10 次各奖 5 积分和 5 成长值，点击领取可一次领完已达标档位。成长值每 100 升一级，最高 5 级。100 积分兑换 1 天普通 VIP，高级会员有效期内不允许降级。
- 会员中心可查看最近 100 条注册或登录验证记录、当前会话及其他登录设备，移除其他设备需图形验证码。设备名称取自客户端声明，可能不准确。退出设备不会撤销 API 密钥。
- 后台 /admin/campaigns 默认不开启优惠。充值档位示例 `30+2 100+15`，单位元。允许自填金额，只有匹配档位才送固定赠金。首充比例 0 至 100%，按首次成功入账判定，金额和赠金在下单时锁定，赞助不参与。会员赠金独立记账，只能优先抵扣会员套餐，不可提现。套餐可限时减价 0 至 90%，按分向下取整，至少 1 分，再应用优惠码和赠金。日期含首尾两天。
- /admin/exceptions 按订单倒序筛选异常。未支付超过半小时含主动弃单。下单失败后仍可能到账，先查渠道流水再处理。缺失交易号的历史已付订单需要人工核对，严禁重复入账。退款先冻结本金和赠金，赠金余额不足时拒绝退款。渠道仅原路退本金，退款待核对时不要再次发起退款。
- /admin/adverts 可分别设置首页、接口详情页的 HTTPS 广告。到期后下一次页面请求自动停止展示。使用外部页面缓存时应同步设置清理策略。
- /admin/spiders 显示站点地图地址数及 14 天首页、文档等访问次数。依据 Baiduspider 自报标识统计，不验证爬虫身份，不记录查询参数，不能作为百度收录证明。
- /admin/environment 查看运行平台、数据文件体积及配置开关。全新宝塔主机在完整解压目录执行 `bash install.sh --check`，再以 root 执行 `bash install.sh --wizard`。核对端口及 HTTPS 站点后输入 INSTALL 确认。已有实例请按升级流程操作。
- 新增 50 个本地接口，含 20 项双数列运算、10 项单数列分析、10 项日期工具和 10 项多行文本处理。数列用英文逗号分项，两个数列之间使用英文分号。非零数绝对值范围为 1e-12 至 1e6。例 `/v1/euclidean?q=0%2C0%3B3%2C4` 返回距离 5。

## v2.0.0 升级与核对

升级前停止新交易，备份二进制、配置和 stream.db，先在副本启动，核对自定义接口路径、未结退款和余额。首次运行扫描订单并建立待核对退款索引，旧退款的人工复核等待时间从迁移时开始计算。旧版程序不认识新增结案状态，回退前需先停单并核对快照以后的交易。

### 资金与退款

- /admin/reports 同时展示按创建日期汇总的订单状态，以及按北京时间实际入账日和确认退款日统计的资金变动。净收等于当日到账减去当日确认的退款，可能为负，不含手续费。赠金单列，冻结中的退款尚未扣减净收。升级当日不计算全天净收。旧记录缺少完整确认日期，不反推历史退款金额。
- AUTO_RECONCILE=1 时，支付宝和微信待核对退款不再受原始下单日期限制，易支付退款仍须人工核对。自动核对不重复提交退款。超过 24 小时的未支付订单仍可在异常中心手工查单。
- REFUND_REVIEW 默认关闭。确需人工处理时设置 REFUND_REVIEW=1 并重启，主管理员可在 /admin/exceptions 对冻结满 24 小时的订单进行复核。先核对商户后台最终状态、原订单、金额及流水。超时、查不到流水或处理中都不能认定失败。
- 完整退款已确认时选择已全额退款。只有渠道已明确终止退款且不会再出款时才可选择失败并解冻。需填写非敏感凭证编号及说明、订单号、管理员密码和图形验证码。解冻只恢复曾扣减的充值本金和会员赠金，赞助不会增加个人余额。结案不可重复，也不会向商户重新发起退款。复核凭证保存在订单详情及审计记录中。该功能由同一主管理员确认，不提供双人复核。

### 接口与巡检

- 内置 500 项，另保留 100 个自定义接口名额。旧库已有同路径配置时沿用旧配置。新增生活数据、几何计算、日期、文本整理、JSON 对象数组各 20 项。示例 `/v1/drivingrange?q=30%2C6` 返回 500。JSON 表格按行数乘字段并集大小限制为 4096 格，数值保留原始写法。
- /admin/health 可按分类、名称或 ID 批选。每轮按目录顺序执行至多 10 个样例，最后一批后重新开始。保存会重置进度。选满 100 项时完整轮询约需 50 分钟加请求时间，重要接口宜缩小范围。
- whois 发生 502 时同源重试一次。GOMOD_MIRROR=1 时 gomod 在 502 后尝试备用源，查询的模块路径会传给该源。两者遇到 5xx 且进程内保留了过期不到 24 小时的成功结果时，可返回带 stale=true 和 cached_until 的旧值。未命中时正常返回错误。404 不使用旧值，巡检绕开缓存。
