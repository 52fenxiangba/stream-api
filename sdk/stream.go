// Package streamapi 提供溪流 API 的零依赖 Go 官方客户端，支持单接口调用、HMAC 签名、自动计费回退、编排流水线与批量聚合。
package streamapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	localHosts = map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true}
	validModes = map[string]bool{"free": true, "Trial": true, "Pass": true, "Pack": true, "Balance": true, "Auto": true}
	idPattern  = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// Error 表示服务端返回的业务或 HTTP 错误。
type Error struct {
	Status    int
	RequestID string
	Message   string
}

func (e *Error) Error() string {
	if e.RequestID != "" {
		return fmt.Sprintf("HTTP %d (%s): %s", e.Status, e.RequestID, e.Message)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
}

// Client 是溪流 API 客户端实例。
type Client struct {
	origin string
	key    string
	secret string
	http   *http.Client
}

// New 创建溪流 API 客户端；生产环境要求 HTTPS 根地址，本地调试放行 127.0.0.1 / localhost / ::1。
func New(site, key string) (*Client, error) {
	if site == "" || strings.ContainsAny(site, "?#") {
		return nil, errors.New("请使用有效的站点根地址")
	}
	u, err := url.Parse(site)
	if err != nil {
		return nil, fmt.Errorf("站点地址无效: %w", err)
	}
	isLocal := u.Scheme == "http" && localHosts[strings.ToLower(u.Hostname())]
	if (u.Scheme != "https" && !isLocal) || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("请使用 HTTPS 站点根地址（本地调试支持 http://127.0.0.1 或 localhost）")
	}
	return &Client{
		origin: u.Scheme + "://" + u.Host,
		key:    key,
		http: &http.Client{
			Timeout:       18 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// WithSecret 配置用于 HMAC-SHA256 请求签名的密钥。
func (c *Client) WithSecret(secret string) *Client {
	c.secret = secret
	return c
}

type callConfig struct {
	mode     string
	maxFee   int
	hasFee   bool
	filename string
	fileData []byte
	hasFile  bool
	timeout  time.Duration
}

// Option 控制单次调用参数。
type Option func(*callConfig)

// WithMode 指定计费方式：free、Trial、Pass、Pack、Balance 或 Auto。
func WithMode(mode string) Option {
	return func(cfg *callConfig) { cfg.mode = mode }
}

// WithMaxFee 指定按量扣余额或 Auto 回退允许的单次最高费用（分）。
func WithMaxFee(cents int) Option {
	return func(cfg *callConfig) { cfg.maxFee = cents; cfg.hasFee = true }
}

// WithFile 指定 multipart 上传文件（仅用于图片类上传接口）。
func WithFile(filename string, data []byte) Option {
	return func(cfg *callConfig) { cfg.filename = filename; cfg.fileData = data; cfg.hasFile = true }
}

// WithTimeout 覆盖默认请求超时。
func WithTimeout(d time.Duration) Option {
	return func(cfg *callConfig) { cfg.timeout = d }
}

// PipeStep 表示 /v1/pipe 的单步编排配置。
type PipeStep struct {
	ID      string `json:"id"`
	Extract string `json:"extract,omitempty"`
	Prefix  string `json:"prefix,omitempty"`
	Suffix  string `json:"suffix,omitempty"`
}

// PipeStepTrace 表示编排单步执行记录。
type PipeStepTrace struct {
	ID   string `json:"id"`
	Code int    `json:"code"`
	Data any    `json:"data"`
	Ms   int64  `json:"ms"`
}

// PipeResult 表示 /v1/pipe 返回结果。
type PipeResult struct {
	Final any             `json:"final"`
	Steps []PipeStepTrace `json:"steps"`
}

// MultiItemResult 表示 /v1/multi 单项结果。
type MultiItemResult struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
	Code  int    `json:"code"`
	Data  any    `json:"data"`
	Ms    int64  `json:"ms"`
}

// MultiResult 表示 /v1/multi 返回结果。
type MultiResult struct {
	Total     int               `json:"total"`
	Succeeded int               `json:"succeeded"`
	Failed    int               `json:"failed"`
	Results   []MultiItemResult `json:"results"`
}

// Call 调用单个接口，成功时返回响应的 data 字段。
func (c *Client) Call(ctx context.Context, id, q string, opts ...Option) (any, error) {
	if !idPattern.MatchString(id) {
		return nil, errors.New("接口 ID 无效")
	}
	cfg := callConfig{mode: "free"}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !validModes[cfg.mode] {
		return nil, errors.New("无效的计费方式")
	}

	var body []byte
	var contentType string
	if cfg.hasFile {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("q", q)
		name := cfg.filename
		if name == "" {
			name = "upload.png"
		}
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(cfg.fileData); err != nil {
			return nil, err
		}
		if err := mw.Close(); err != nil {
			return nil, err
		}
		body = buf.Bytes()
		contentType = mw.FormDataContentType()
	} else {
		var err error
		body, err = json.Marshal(map[string]string{"q": q})
		if err != nil {
			return nil, err
		}
		contentType = "application/json"
	}
	return c.doJSON(ctx, "/v1/"+id, contentType, body, cfg)
}

// Pipe 调用 /v1/pipe 执行多步流水线编排。
func (c *Client) Pipe(ctx context.Context, q string, steps []PipeStep, opts ...Option) (*PipeResult, error) {
	cfg := callConfig{mode: "free"}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	body, err := json.Marshal(map[string]any{"q": q, "steps": steps})
	if err != nil {
		return nil, err
	}
	data, err := c.doJSON(ctx, "/v1/pipe", "application/json", body, cfg)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var out PipeResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Multi 调用 /v1/multi 对同一接口并发批量执行多条输入。
func (c *Client) Multi(ctx context.Context, id string, items []string, opts ...Option) (*MultiResult, error) {
	cfg := callConfig{mode: "free"}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	body, err := json.Marshal(map[string]any{"id": id, "items": items})
	if err != nil {
		return nil, err
	}
	data, err := c.doJSON(ctx, "/v1/multi", "application/json", body, cfg)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var out MultiResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) doJSON(ctx context.Context, path, contentType string, body []byte, cfg callConfig) (any, error) {
	if cfg.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", contentType)
	if c.key != "" {
		req.Header.Set("X-API-Key", c.key)
	}
	if cfg.mode != "" && cfg.mode != "free" {
		req.Header.Set("X-Use-"+cfg.mode, "1")
	}
	if cfg.hasFee && (cfg.mode == "Balance" || cfg.mode == "Auto") {
		req.Header.Set("X-Max-Fee", strconv.Itoa(cfg.maxFee))
	}
	if c.secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		sum := sha256.Sum256(body)
		canonical := fmt.Sprintf("%s\n%s\n%s\n%s\n%x", req.Method, req.URL.Path, req.URL.RawQuery, ts, sum)
		mac := hmac.New(sha256.New, []byte(c.secret))
		mac.Write([]byte(canonical))
		req.Header.Set("X-Timestamp", ts)
		req.Header.Set("X-Signature", fmt.Sprintf("%x", mac.Sum(nil)))
	}

	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	reqID := res.Header.Get("X-Request-Id")
	var parsed struct {
		Code int `json:"code"`
		Data any `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		msg := string(raw)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, &Error{Status: res.StatusCode, RequestID: reqID, Message: msg}
	}
	if res.StatusCode != http.StatusOK || parsed.Code != http.StatusOK {
		code := parsed.Code
		if code == 0 {
			code = res.StatusCode
		}
		return nil, &Error{Status: code, RequestID: reqID, Message: fmt.Sprint(parsed.Data)}
	}
	return parsed.Data, nil
}
