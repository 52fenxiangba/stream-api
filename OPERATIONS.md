# 溪流 API 运行与升级手册

## 宝塔部署

1. 使用 Linux amd64 包。把压缩包上传到独立目录，例如 /www/server/stream-api。解压并给 stream-api 文件执行权限。程序目录不能通过静态网站直接下载，使用独立非 root 账号运行，工作目录仅运行账号可写。
2. 在宝塔进程守护器中将工作目录设为 /www/server/stream-api，启动命令设为 /www/server/stream-api/stream-api。首次设置 ADMIN_PASSWORD 为 12 至 128 字节的随机密码，设置 SITE_URL 为实际域名（如 https://api.example.com，无尾斜杠），LISTEN=127.0.0.1:8080。程序自动创建数据库，首次登录后移除启动密码变量。禁止将密钥、备份或含敏感信息的日志上传 Git。
3. 用宝塔创建反代站点，开启 HTTPS。代理到 http://127.0.0.1:8080，透传原 Host 和请求体，禁止代理缓存账户与接口页，设置上传上限至少 5 MiB。仅当本机代理覆盖 X-Real-IP 且上游地址可信时使用 TRUST_LOCAL_PROXY=1。若前面还有 CDN，请在反代层核实来源再传递真实 IP。
4. 访问 /admin/login，用 admin 登录，配置名称、公告、收录、套餐、接口和友链。首页 /，使用指南 /guide，套餐 /plans，会员 /member，赞助 /sponsor。生产环境配置用途、隐私说明及边缘访问频率控制。

## 数据源

默认首页显示 112 项。未配置的 11 项在后台显示待配置，不进入默认目录或站点地图。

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

AUTO_RECONCILE=1 后，每十分钟检查最近 24 小时创建的未付款订单及适用的待核对退款，每秒最多处理一笔。更早的订单手工查单。本功能不下载日账单，仍须与商户账单对账。今日收款为当日系统确认的总额，未减退款，不是净收入。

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
| [Go 公共代理](https://proxy.golang.org/) | gomod | golang.org/x/text |
| [npm 周下载](https://github.com/npm/registry/blob/main/docs/download-counts.md) | downloads | vue |
| [GitHub 仓库语言](https://docs.github.com/en/rest/repos/repos#list-repository-languages) | languages | golang/go |
| [Crossref](https://www.crossref.org/documentation/retrieve-metadata/rest-api/) | doi | 10.1038/nature12373 |

外部查询会将参数传递给对应服务，默认缓存 1800 秒。请勿输入内部模块路径、未发布项目名或私密内容。未使用站长令牌，样例可公开调用，商用前须核对各服务的许可、配额以及隐私要求。Go 模块仅支持小写路径，DOI 支持常用格式。界面设计参考 [aa1.cn](https://api.aa1.cn/) 的随机接口、专题和最新列表，以及 [Public APIs](https://github.com/public-apis/public-apis) 和 [中文目录](https://github.com/llf007/public-apis-cn) 的分类思路。未复制站点资源或转发第三方聚合平台接口。

## v1.2.0 升级与运营

1. 停止旧进程，备份旧程序、配置和 stream.db。在副本验证后替换程序，保留工作目录。Linux amd64 解压后执行 chmod +x stream-api。回滚要恢复配套的数据库快照，先核对快照之后的新增订单及回调。
2. 会员登录 /developer 投稿，管理员在 /admin/submissions 核对数据授权、返回字段、参数和示例。先将可信 HTTPS 完整地址加入 ALLOWED_ENDPOINTS 并重启，审核通过才发布。不要在地址中加入密钥。发布前确认开发者愿意公开署名。
3. 在 /admin/transfer 导出自定义接口，按相同 JSON 数组结构一次追加 1 至 50 条。重复或不合法的项目导致整批拒绝。导出文件需妥善保管，不能用于恢复订单或账号。
4. /admin/feedback 审核 1 至 5 星评价。报错单独处理，不对外展示。/admin/appearance 切换首页，/ranking 查看排行。会员签到增加 50 次日额度，邀请当日前五位注册用户每位增加 100 次。北京时间零点清零，分钟限额不变，不涉及资金。公开推广前请在网关限制批量注册。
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

- /admin/health 最多勾选十项，默认关闭。进程启动及每轮结束 5 分钟后直接执行样例，跳过上传、IP、缺失配置、已关闭接口和维护期。不会扣用户次数、计入请求榜单或走应用缓存。外部接口会消耗上游配额。七日图按当日全部巡检请求的 HTTP 200 占比计算，刷新页面更新。4xx 记录样例告警，5xx 与实际调用共享故障判断。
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
