package main

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
)

type runtimeConfigSnapshot struct {
	owner  *bolt.DB
	values map[string]string
}

var runtimeCfg atomic.Pointer[runtimeConfigSnapshot]

// readEnv 优先读取后台保存的运行时配置（绑定当前 db 实例，避免测试间污染），启动级变量仅读进程环境。
func readEnv(k string) string {
	switch k {
	case "ADMIN_PASSWORD", "LISTEN", "STREAM_CONFIG_KEY":
		return os.Getenv(k)
	}
	if db != nil {
		if snap := runtimeCfg.Load(); snap != nil && snap.owner == db {
			if v, ok := snap.values[k]; ok {
				return v
			}
		}
	}
	return os.Getenv(k)
}

func loadRuntimeConfig(t *bolt.Tx) error {
	values := read[map[string]string](t, "runtime-config")
	if values == nil {
		values = map[string]string{}
	}
	runtimeCfg.Store(&runtimeConfigSnapshot{owner: t.DB(), values: values})
	return nil
}

type configFieldDef struct {
	Key    string
	Label  string
	Kind   string // text, secret, bool, int, url, pem_priv, pem_pub, list
	Hint   string
	MaxInt int
}

type configGroupDef struct {
	ID     string
	Title  string
	Desc   string
	Fields []configFieldDef
}

var configGroups = []configGroupDef{
	{
		ID:    "epay",
		Title: "易支付 V1 渠道配置",
		Desc:  "保存后立即生效，无需重启服务。敏感密钥留空保持不变，勾选清除可删除。",
		Fields: []configFieldDef{
			{Key: "EPAY_URL", Label: "提交地址 EPAY_URL", Kind: "url", Hint: "完整 HTTPS submit.php 地址"},
			{Key: "EPAY_API", Label: "查单地址 EPAY_API（可选）", Kind: "url", Hint: "完整 HTTPS api.php 地址，用于主动查单/自动补查"},
			{Key: "EPAY_PID", Label: "商户 PID（EPAY_PID）", Kind: "text"},
			{Key: "EPAY_KEY", Label: "商户密钥（EPAY_KEY）", Kind: "secret"},
		},
	},
	{
		ID:    "alipay",
		Title: "支付宝电脑网站支付（RSA2）",
		Desc:  "私钥/公钥支持直接粘贴 PEM 原文，也兼容填服务器上的绝对路径。",
		Fields: []configFieldDef{
			{Key: "ALI_APP", Label: "应用 ID（ALI_APP）", Kind: "text"},
			{Key: "ALI_SELLER", Label: "收款账号 ID（ALI_SELLER）", Kind: "text"},
			{Key: "ALI_PRIVATE", Label: "应用私钥（PKCS#8 PEM 或路径）", Kind: "pem_priv"},
			{Key: "ALI_PUBLIC", Label: "支付宝公钥（PKIX PEM 或路径）", Kind: "pem_pub"},
		},
	},
	{
		ID:    "wx",
		Title: "微信支付 Native API v3",
		Desc:  "支持直接粘贴商户私钥与微信支付公钥 PEM 原文，APIv3 密钥须为 32 字节。",
		Fields: []configFieldDef{
			{Key: "WX_APP", Label: "AppID（WX_APP）", Kind: "text"},
			{Key: "WX_MCH", Label: "商户号（WX_MCH）", Kind: "text"},
			{Key: "WX_SERIAL", Label: "商户证书序列号（WX_SERIAL）", Kind: "text"},
			{Key: "WX_PUBLIC_ID", Label: "微信支付公钥 ID（WX_PUBLIC_ID）", Kind: "text"},
			{Key: "WX_KEY", Label: "APIv3 密钥（WX_KEY，32 字节）", Kind: "secret"},
			{Key: "WX_PRIVATE", Label: "商户私钥（PKCS#8 PEM 或路径）", Kind: "pem_priv"},
			{Key: "WX_PUBLIC", Label: "微信支付公钥（PKIX PEM 或路径）", Kind: "pem_pub"},
		},
	},
	{
		ID:    "pay_ops",
		Title: "订单核对与退款开关",
		Desc:  "切换后下一轮定时任务或下次退款操作立即生效。",
		Fields: []configFieldDef{
			{Key: "AUTO_RECONCILE", Label: "启用自动补查（每 10 分钟核对近 24 小时待付订单）", Kind: "bool"},
			{Key: "ENABLE_REFUNDS", Label: "允许管理员发起原路全额退款", Kind: "bool"},
			{Key: "REFUND_REVIEW", Label: "启用超时退款人工复核（超过 24 小时）", Kind: "bool"},
		},
	},
	{
		ID:    "ai",
		Title: "AI 内容中心模型配置",
		Desc:  "兼容 OpenAI Chat Completions 格式，保存后立即可在 /admin/ai 启用生成。",
		Fields: []configFieldDef{
			{Key: "AI_ENDPOINT", Label: "API 请求地址（AI_ENDPOINT）", Kind: "url", Hint: "完整公网 HTTPS 地址，如 https://api.openai.com/v1/chat/completions"},
			{Key: "AI_MODEL", Label: "模型名称（AI_MODEL）", Kind: "text", Hint: "如 gpt-4o-mini"},
			{Key: "AI_API_KEY", Label: "API 密钥（AI_API_KEY）", Kind: "secret"},
			{Key: "AI_DAILY_CALLS", Label: "每日调用上限（0=关闭，1–10000）", Kind: "int", MaxInt: 10000},
			{Key: "AI_INPUT_PRICE", Label: "输入单价（分 / 百万 tokens）", Kind: "int", MaxInt: 1000000},
			{Key: "AI_OUTPUT_PRICE", Label: "输出单价（分 / 百万 tokens）", Kind: "int", MaxInt: 1000000},
		},
	},
	{
		ID:    "smtp",
		Title: "SMTP 邮箱验证码配置",
		Desc:  "用于注册/登录/找回密码与站内消息邮件提醒，使用 465 SSL 连接。",
		Fields: []configFieldDef{
			{Key: "SMTP_HOST", Label: "SMTP 服务器（SMTP_HOST）", Kind: "text", Hint: "如 smtp.qq.com"},
			{Key: "SMTP_USER", Label: "SMTP 账号（SMTP_USER）", Kind: "text"},
			{Key: "SMTP_PASS", Label: "SMTP 授权码/密码（SMTP_PASS）", Kind: "secret"},
			{Key: "SMTP_FROM", Label: "发件人地址（SMTP_FROM，留空用账号）", Kind: "text"},
			{Key: "SMTP_ALLOWED_HOSTS", Label: "允许的主机列表（SMTP_ALLOWED_HOSTS）", Kind: "list", Hint: "逗号或换行分隔"},
		},
	},
	{
		ID:    "ali_sms",
		Title: "阿里云短信配置",
		Desc:  "在「验证码渠道」切换短信渠道为阿里云后使用。",
		Fields: []configFieldDef{
			{Key: "ALIBABA_CLOUD_ACCESS_KEY_ID", Label: "AccessKey ID", Kind: "text"},
			{Key: "ALIBABA_CLOUD_ACCESS_KEY_SECRET", Label: "AccessKey Secret", Kind: "secret"},
			{Key: "ALI_SMS_SIGN", Label: "短信签名（ALI_SMS_SIGN）", Kind: "text"},
			{Key: "ALI_SMS_TEMPLATE", Label: "短信模板 CODE（ALI_SMS_TEMPLATE）", Kind: "text"},
		},
	},
	{
		ID:    "tc_sms",
		Title: "腾讯云短信配置",
		Desc:  "在「验证码渠道」切换短信渠道为腾讯云后使用。",
		Fields: []configFieldDef{
			{Key: "TC_SECRET_ID", Label: "SecretId（TC_SECRET_ID）", Kind: "text"},
			{Key: "TC_SECRET_KEY", Label: "SecretKey（TC_SECRET_KEY）", Kind: "secret"},
			{Key: "TC_SMS_APP", Label: "SdkAppId（TC_SMS_APP）", Kind: "text"},
			{Key: "TC_SMS_SIGN", Label: "短信签名（TC_SMS_SIGN）", Kind: "text"},
			{Key: "TC_SMS_TEMPLATE", Label: "短信模板 ID（TC_SMS_TEMPLATE）", Kind: "text"},
		},
	},
	{
		ID:    "sources",
		Title: "数据源白名单与第三方密钥",
		Desc:  "控制允许新增/路由的上游 HTTPS 地址、自管域名检测范围及第三方查询密钥。",
		Fields: []configFieldDef{
			{Key: "ALLOWED_ENDPOINTS", Label: "上游允许列表（ALLOWED_ENDPOINTS）", Kind: "list", Hint: "完整 HTTPS 地址，逗号或换行分隔，不含查询参数"},
			{Key: "SITE_DOMAINS", Label: "自管检测域名（SITE_DOMAINS）", Kind: "list", Hint: "小写域名，逗号或换行分隔，用于 dns/title/favicon/ssl"},
			{Key: "METEO_KEY", Label: "Open-Meteo 商业密钥（METEO_KEY）", Kind: "secret"},
			{Key: "STREAM_GITHUB_TOKEN", Label: "GitHub 令牌（用于检查新版本）", Kind: "secret"},
			{Key: "GOMOD_MIRROR", Label: "启用 Go 模块国内镜像回退（goproxy.cn）", Kind: "bool"},
		},
	},
	{
		ID:    "seo_push",
		Title: "搜索引擎推送令牌",
		Desc:  "配置后可在「搜索推送」页面开启百度与 IndexNow 自动推送。",
		Fields: []configFieldDef{
			{Key: "BAIDU_TOKEN", Label: "百度推送准入密钥（BAIDU_TOKEN）", Kind: "secret"},
			{Key: "INDEXNOW_KEY", Label: "IndexNow 密钥（8–128 位字母数字连字符）", Kind: "text"},
		},
	},
	{
		ID:    "ops",
		Title: "运维、监控、代理与缓存",
		Desc:  "所有开关与令牌保存后立即生效，Redis 地址变更会自动热重连。",
		Fields: []configFieldDef{
			{Key: "METRICS_TOKEN", Label: "Prometheus 指标采集令牌（METRICS_TOKEN）", Kind: "secret"},
			{Key: "ALERT_WEBHOOK", Label: "故障告警 Webhook 地址（HTTPS）", Kind: "secret"},
			{Key: "REDIS_URL", Label: "Redis 缓存地址（redis:// 或 rediss://）", Kind: "secret"},
			{Key: "AUTO_BACKUP", Label: "启用每日自动快照备份（保留 7 天）", Kind: "bool"},
			{Key: "TRUST_LOCAL_PROXY", Label: "信任本机反向代理 X-Real-IP（宝塔部署必开）", Kind: "bool"},
			{Key: "TRUST_REGION", Label: "信任本机反代传入的 X-Region-Code 地区头", Kind: "bool"},
			{Key: "ALLOW_UPGRADE", Label: "启用后台 Linux amd64 在线升级/回滚", Kind: "bool"},
			{Key: "UPGRADE_URL", Label: "在线升级直链（UPGRADE_URL）", Kind: "url", Hint: "HTTPS 直链，指向 stream-api 二进制"},
			{Key: "UPGRADE_SHA256", Label: "在线升级二进制 SHA-256（64 位十六进制）", Kind: "text"},
		},
	},
}

type ConfigFieldView struct {
	Key        string
	Label      string
	Kind       string
	Hint       string
	Value      string
	Configured bool
	Sensitive  bool
}

type ConfigGroupView struct {
	ID     string
	Title  string
	Desc   string
	Fields []ConfigFieldView
}

type ConfigPage struct {
	ConfigGroups   []ConfigGroupView
	UpstreamTokens []string
	SiteURLRO      string
	ListenRO       string
	SavedNotice    string
}

func isSensitiveConfigField(kind string) bool {
	return kind == "secret" || kind == "pem_priv"
}

func configGroupByID(id string) (configGroupDef, bool) {
	for _, g := range configGroups {
		if g.ID == id {
			return g, true
		}
	}
	return configGroupDef{}, false
}

func configPage(t *bolt.Tx, p *Page) {
	if p.Tab != "config" && p.Tab != "channels" {
		return
	}
	stored := read[map[string]string](t, "runtime-config")
	groups := make([]ConfigGroupView, 0, len(configGroups))
	for _, g := range configGroups {
		if p.Tab == "channels" && g.ID != "epay" && g.ID != "alipay" && g.ID != "wx" {
			continue
		}
		gv := ConfigGroupView{ID: g.ID, Title: g.Title, Desc: g.Desc}
		for _, f := range g.Fields {
			cur := env(f.Key)
			sens := isSensitiveConfigField(f.Kind)
			fv := ConfigFieldView{
				Key:        f.Key,
				Label:      f.Label,
				Kind:       f.Kind,
				Hint:       f.Hint,
				Configured: cur != "",
				Sensitive:  sens,
			}
			if !sens {
				fv.Value = cur
			}
			gv.Fields = append(gv.Fields, fv)
		}
		groups = append(groups, gv)
	}
	var tokens []string
	for k, v := range stored {
		if strings.HasPrefix(k, "UPSTREAM_") && v != "" {
			tokens = append(tokens, k)
		}
	}
	sort.Strings(tokens)
	p.ConfigPage = ConfigPage{
		ConfigGroups:   groups,
		UpstreamTokens: tokens,
		SiteURLRO:      base,
		ListenRO:       os.Getenv("LISTEN"),
	}
}

func validatePEMText(raw string, pub bool) error {
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return fmt.Errorf("PEM 格式无效，请检查首尾 BEGIN/END 标记")
	}
	if pub {
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return fmt.Errorf("公钥须为有效的 PKIX PEM 格式")
		}
		rk, ok := parsed.(*rsa.PublicKey)
		if !ok || rk.Size() < 256 {
			return fmt.Errorf("RSA 公钥长度至少 2048 位")
		}
		return nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("私钥须为无口令的 PKCS#8 PEM 格式")
	}
	rk, ok := parsed.(*rsa.PrivateKey)
	if !ok || rk.Size() < 256 {
		return fmt.Errorf("RSA 私钥长度至少 2048 位")
	}
	return nil
}

func normalizeListConfig(raw string, key string) (string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	var cleaned []string
	for _, s := range parts {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if key == "ALLOWED_ENDPOINTS" {
			u, err := url.Parse(s)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return "", fmt.Errorf("ALLOWED_ENDPOINTS 中包含无效 HTTPS 地址: %s", s)
			}
		} else if key == "SITE_DOMAINS" {
			s = strings.ToLower(s)
			if strings.ContainsAny(s, ":/?#\\ ") || !strings.Contains(s, ".") {
				return "", fmt.Errorf("SITE_DOMAINS 请填写不带协议和端口的小写域名: %s", s)
			}
		} else if key == "SMTP_ALLOWED_HOSTS" {
			if strings.ContainsAny(s, ":/?#\\ ") {
				return "", fmt.Errorf("SMTP_ALLOWED_HOSTS 主机格式无效: %s", s)
			}
		}
		if !slices.Contains(cleaned, s) {
			cleaned = append(cleaned, s)
		}
	}
	return strings.Join(cleaned, ","), nil
}

func validateConfigValue(f configFieldDef, val string) (string, error) {
	val = strings.TrimSpace(val)
	if val == "" {
		return "", nil
	}
	if f.Key == "WX_KEY" && len(val) != 32 {
		return "", fmt.Errorf("WX_KEY 必须为 32 字节")
	}
	if f.Key == "INDEXNOW_KEY" && !indexNowPattern.MatchString(val) {
		return "", fmt.Errorf("INDEXNOW_KEY 须为 8–128 位字母、数字或连字符")
	}
	if f.Key == "UPGRADE_SHA256" {
		b, err := hex.DecodeString(val)
		if err != nil || len(b) != 32 {
			return "", fmt.Errorf("UPGRADE_SHA256 须为 64 位十六进制 SHA-256")
		}
		return strings.ToLower(val), nil
	}
	if f.Key == "REDIS_URL" {
		u, err := url.Parse(val)
		if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Hostname() == "" {
			return "", fmt.Errorf("REDIS_URL 须为 redis:// 或 rediss:// 地址")
		}
		return val, nil
	}
	if f.Key == "ALERT_WEBHOOK" {
		u, err := url.Parse(val)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return "", fmt.Errorf("ALERT_WEBHOOK 须为有效的 HTTPS 地址")
		}
		return val, nil
	}
	if f.Key == "SMTP_FROM" && address(val) == "" {
		return "", fmt.Errorf("SMTP_FROM 不是有效的邮箱地址")
	}
	switch f.Kind {
	case "url":
		u, err := url.Parse(val)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return "", fmt.Errorf("%s 须为有效的 HTTPS 地址", f.Key)
		}
		return val, nil
	case "int":
		n, err := strconv.Atoi(val)
		if err != nil || n < 0 || (f.MaxInt > 0 && n > f.MaxInt) {
			return "", fmt.Errorf("%s 数值须在 0 到 %d 之间", f.Key, f.MaxInt)
		}
		return strconv.Itoa(n), nil
	case "pem_priv":
		if strings.Contains(val, "-----BEGIN ") {
			if err := validatePEMText(val, false); err != nil {
				return "", fmt.Errorf("%s: %w", f.Key, err)
			}
			return val, nil
		}
		if strings.ContainsAny(val, "\r\n") {
			return "", fmt.Errorf("%s 请输入 PEM 原文或有效文件路径", f.Key)
		}
		return val, nil
	case "pem_pub":
		if strings.Contains(val, "-----BEGIN ") {
			if err := validatePEMText(val, true); err != nil {
				return "", fmt.Errorf("%s: %w", f.Key, err)
			}
			return val, nil
		}
		if strings.ContainsAny(val, "\r\n") {
			return "", fmt.Errorf("%s 请输入 PEM 原文或有效文件路径", f.Key)
		}
		return val, nil
	case "list":
		return normalizeListConfig(val, f.Key)
	default:
		if strings.ContainsAny(val, "\r\n") || len(val) > 1024 {
			return "", fmt.Errorf("%s 包含非法换行或长度超出限制", f.Key)
		}
		return val, nil
	}
}

func saveRuntimeConfigAction(t *bolt.Tx, u User, r *http.Request) error {
	if !u.Admin || !passwordOKReq(u, r, r.PostFormValue("pass")) {
		return fmt.Errorf("需要主管理员密码")
	}
	groupID := strings.TrimSpace(r.PostFormValue("group"))
	g, ok := configGroupByID(groupID)
	if !ok {
		return fmt.Errorf("未知配置分组")
	}
	stored := read[map[string]string](t, "runtime-config")
	if stored == nil {
		stored = map[string]string{}
	}
	redisChanged := false
	rsaChanged := false
	for _, f := range g.Fields {
		if f.Kind == "bool" {
			next := "0"
			if r.PostFormValue(f.Key) == "1" {
				next = "1"
			}
			stored[f.Key] = next
			continue
		}
		if r.PostFormValue("clear_"+f.Key) == "1" {
			delete(stored, f.Key)
			if f.Key == "REDIS_URL" {
				redisChanged = true
			}
			if f.Kind == "pem_priv" || f.Kind == "pem_pub" {
				rsaChanged = true
			}
			continue
		}
		if !r.PostForm.Has(f.Key) {
			continue
		}
		raw := strings.TrimSpace(r.PostFormValue(f.Key))
		if raw == "" {
			if isSensitiveConfigField(f.Kind) {
				// 敏感字段留空表示保留原值
				continue
			}
			delete(stored, f.Key)
			if f.Key == "REDIS_URL" {
				redisChanged = true
			}
			continue
		}
		norm, err := validateConfigValue(f, raw)
		if err != nil {
			return err
		}
		stored[f.Key] = norm
		if f.Key == "REDIS_URL" {
			redisChanged = true
		}
		if f.Kind == "pem_priv" || f.Kind == "pem_pub" {
			rsaChanged = true
		}
	}
	if err := put(t, "runtime-config", stored); err != nil {
		return err
	}
	owner := t.DB()
	snapValues := make(map[string]string, len(stored))
	for k, v := range stored {
		snapValues[k] = v
	}
	t.OnCommit(func() {
		runtimeCfg.Store(&runtimeConfigSnapshot{owner: owner, values: snapValues})
		if rsaChanged {
			clearRSACache()
		}
		if redisChanged {
			reconnectCache()
		}
	})
	return event(t, "audit", "更新系统配置分组 · "+groupID)
}

var upstreamKeyNameRE = regexp.MustCompile(`^[A-Z0-9_]{1,64}$`)

func saveUpstreamTokenAction(t *bolt.Tx, u User, r *http.Request) error {
	if !u.Admin || !passwordOKReq(u, r, r.PostFormValue("pass")) {
		return fmt.Errorf("需要主管理员密码")
	}
	name := strings.ToUpper(strings.TrimSpace(r.PostFormValue("token_name")))
	name = strings.TrimPrefix(name, "UPSTREAM_")
	if !upstreamKeyNameRE.MatchString(name) {
		return fmt.Errorf("令牌名称须为 1–64 位大写字母、数字或下划线")
	}
	key := "UPSTREAM_" + name
	stored := read[map[string]string](t, "runtime-config")
	if stored == nil {
		stored = map[string]string{}
	}
	if r.PostFormValue("remove") == "1" {
		delete(stored, key)
	} else {
		val := strings.TrimSpace(r.PostFormValue("token_value"))
		if val == "" || strings.ContainsAny(val, "\r\n") || len(val) > 1024 {
			return fmt.Errorf("请填写有效的上游令牌")
		}
		stored[key] = val
	}
	if err := put(t, "runtime-config", stored); err != nil {
		return err
	}
	owner := t.DB()
	snapValues := make(map[string]string, len(stored))
	for k, v := range stored {
		snapValues[k] = v
	}
	t.OnCommit(func() {
		runtimeCfg.Store(&runtimeConfigSnapshot{owner: owner, values: snapValues})
	})
	return event(t, "audit", "更新上游令牌 · "+key)
}
