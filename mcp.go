package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func mcpReply(w http.ResponseWriter, status int, id json.RawMessage, result any, rpcErr *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.WriteHeader(status)
	resp := struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result,omitempty"`
		Error   any             `json:"error,omitempty"`
	}{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
	if len(resp.ID) == 0 {
		resp.ID = json.RawMessage("null")
	}
	if rpcErr != nil {
		resp.Error = rpcErr
		resp.Result = nil
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func mcpErr(w http.ResponseWriter, status int, id json.RawMessage, code int, msg string) {
	mcpReply(w, status, id, nil, &struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}{Code: code, Message: msg})
}

func toolDescription(a API) string {
	desc := strings.TrimSpace(a.Answer)
	if desc == "" {
		desc = strings.TrimSpace(a.Desc)
	}
	if a.Field != "" {
		desc += "（参数 q: " + a.Field + "）"
	}
	if a.Fee > 0 {
		desc += fmt.Sprintf(" [收费 %d 分/次]", a.Fee)
	} else if a.SuperOnly {
		desc += " [SVIP]"
	} else if a.VIP {
		desc += " [VIP]"
	}
	return desc
}

func toolSchema(a API) map[string]any {
	prop := map[string]any{
		"type":        "string",
		"description": a.Field,
	}
	if a.Sample != "" {
		prop["default"] = a.Sample
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"q": prop,
		},
		"required": []string{},
	}
}

func mcpToolList(t *bolt.Tx, r *http.Request, u User, ruleKey string, includeNoIndex bool) []API {
	q := r.URL.Query()
	group := strings.TrimSpace(q.Get("group"))
	term := strings.ToLower(strings.TrimSpace(q.Get("q")))
	var out []API
	for _, a := range list(t) {
		if a.closed() || missing(a) || a.Upload {
			continue
		}
		if !includeNoIndex && a.NoIndex {
			continue
		}
		if !a.eligible(u) {
			continue
		}
		if ruleKey != "" && !keyPermittedFor(t, r, ruleKey, a.ID, "POST") {
			continue
		}
		if group != "" && a.Group != group {
			continue
		}
		if term != "" && !strings.Contains(strings.ToLower(a.ID+" "+a.Name+" "+a.Group+" "+a.Desc+" "+a.SearchAliases()), term) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func mcpMethodHint(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Allow", "POST")
	w.Header().Set("X-Robots-Tag", "noindex")
	jsonReply(w, 405, "MCP 端点请使用 POST application/json 发送 JSON-RPC 2.0 请求")
}

func mcpHandler(w http.ResponseWriter, r *http.Request) {
	reqID := newRequestID()
	w, trace, finish := startTrace(w, reqID, "MCP")
	defer finish()
	w.Header().Set("X-Request-Id", reqID)
	body, err := io.ReadAll(io.LimitReader(r.Body, (128<<10)+1))
	if err != nil || len(body) > 128<<10 {
		mcpErr(w, 400, nil, -32700, "请求体过大或读取失败")
		return
	}
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	var req mcpRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
		mcpErr(w, 400, req.ID, -32700, "无效的 JSON-RPC 2.0 请求")
		return
	}

	var user User
	var ruleKey, rawKey, siteName string
	_ = db.View(func(t *bolt.Tx) error {
		user = current(t, r)
		_, ruleKey, _, rawKey = requestKeyContext(t, r)
		siteName = settings(t).Name
		return nil
	})
	if rawKey != "" && user.Name == "" {
		mcpErr(w, 401, req.ID, -32001, "API 密钥无效")
		return
	}

	// JSON-RPC 通知（无 id）直接返回 202
	if len(req.ID) == 0 || string(req.ID) == "null" || strings.HasPrefix(req.Method, "notifications/") {
		w.Header().Set("X-Robots-Tag", "noindex")
		w.WriteHeader(202)
		return
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		proto := "2025-03-26"
		if params.ProtocolVersion == "2024-11-05" {
			proto = "2024-11-05"
		}
		if siteName == "" {
			siteName = "溪流 API"
		}
		mcpReply(w, 200, req.ID, map[string]any{
			"protocolVersion": proto,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    siteName + " MCP",
				"version": releaseVersion,
			},
			"instructions": "使用 tools/list 浏览可用工具（支持 URL 参数 ?group=...&q=...&limit=... 过滤范围），使用 tools/call 传入参数 q 调用。",
		}, nil)
	case "ping":
		mcpReply(w, 200, req.ID, map[string]any{}, nil)
	case "tools/list":
		var params struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(req.Params, &params)
		limit := 40
		if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
			if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
				limit = min(n, 128)
			}
		}
		offset := 0
		if params.Cursor != "" {
			if n, err := strconv.Atoi(params.Cursor); err == nil && n >= 0 {
				offset = n
			}
		}
		var items []API
		if err := db.View(func(t *bolt.Tx) error {
			items = mcpToolList(t, r, user, ruleKey, false)
			return nil
		}); err != nil {
			mcpErr(w, 503, req.ID, -32000, "数据库暂不可用")
			return
		}
		if offset > len(items) {
			offset = len(items)
		}
		end := min(len(items), offset+limit)
		tools := make([]map[string]any, 0, end-offset)
		for _, a := range items[offset:end] {
			tools = append(tools, map[string]any{
				"name":        a.ID,
				"description": toolDescription(a),
				"inputSchema": toolSchema(a),
			})
		}
		res := map[string]any{"tools": tools}
		if end < len(items) {
			res["nextCursor"] = strconv.Itoa(end)
		}
		mcpReply(w, 200, req.ID, res, nil)
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			mcpErr(w, 400, req.ID, -32602, "请提供有效的工具 name 与 arguments")
			return
		}
		qVal := ""
		if len(params.Arguments) > 0 && string(params.Arguments) != "null" {
			var argMap map[string]any
			if err := json.Unmarshal(params.Arguments, &argMap); err == nil {
				if rawQ, ok := argMap["q"]; ok && rawQ != nil {
					if s, ok := rawQ.(string); ok {
						qVal = s
					} else if b, err := json.Marshal(rawQ); err == nil {
						qVal = string(b)
					}
				}
			}
		}
		start := time.Now()
		id := params.Name
		var a API
		var mode, resolvedMode string
		var allowed bool
		var rl RateLimitInfo
		var releasePaid func()
		defer func() {
			if releasePaid != nil {
				releasePaid()
			}
		}()
		e := db.Update(func(t *bolt.Tx) error {
			if settings(t).Maintenance {
				return errMaintenance
			}
			user = current(t, r)
			_, ruleKey, _, rawKey = requestKeyContext(t, r)
			a, _ = findAPI(t, id)
			if a.ID == "" || a.closed() || missing(a) || a.Upload {
				return nil
			}
			if ruleKey != "" {
				if err := verifyKeySignature(keyRule(t, ruleKey), r); err != nil {
					return err
				}
			}
			if user.Name != "" && !keyPermittedFor(t, r, ruleKey, id, "POST") {
				return errRestricted
			}
			if paused(t, id) {
				return errPaused
			}
			if e := cleanExpired(t); e != nil {
				return e
			}
			if err := callToken(t, r, user, false); err != nil {
				return err
			}
			mode = effectivePaymentMode(t, r, user)
			if a.Fee > 0 {
				releasePaid, resolvedMode, allowed = reservePaidFlightMode(t, r, user, a, mode)
			}
			var err error
			rl, err = reserveN(t, r, user, 1)
			return err
		})
		writeGatewayHeaders(w, reqID, rl, resolvedMode)
		if code := tokenStatus(e); code != 0 {
			mcpErr(w, code, req.ID, -32000, e.Error())
			return
		}
		if e == errSignature {
			recordAPIObs(id, 401, time.Since(start).Microseconds())
			mcpErr(w, 401, req.ID, -32001, e.Error())
			return
		}
		if e == errRestricted {
			recordAPIObs(id, 403, time.Since(start).Microseconds())
			mcpErr(w, 403, req.ID, -32003, e.Error())
			return
		}
		if e == errPaused || e == errMaintenance {
			recordAPIObs(id, 503, time.Since(start).Microseconds())
			mcpErr(w, 503, req.ID, -32000, e.Error())
			return
		}
		if e == errQuota {
			recordAPIObs(id, 429, time.Since(start).Microseconds())
			mcpErr(w, 429, req.ID, -32029, e.Error())
			return
		}
		if e != nil {
			recordAPIObs(id, 500, time.Since(start).Microseconds())
			mcpErr(w, 500, req.ID, -32000, "配额读取失败")
			return
		}
		if a.ID == "" || a.closed() || missing(a) || a.Upload {
			mcpErr(w, 404, req.ID, -32602, "工具不存在、不可用或暂不支持上传型接口")
			return
		}
		var data any
		var status int
		if !a.eligible(user) {
			data, status = a.Access()+"，当前等级无权使用", 403
		} else if a.Fee > 0 && !allowed {
			data, status = errPayment.Error(), 402
		} else {
			data, status = executeTextAPI(r.Context(), a, qVal, r)
		}
		elapsed := time.Since(start).Microseconds()
		trace.step(a.ID, status, elapsed)
		if err := db.Batch(func(t *bolt.Tx) error {
			if status == 200 {
				settleMode := resolvedMode
				if settleMode == "" {
					settleMode = mode
				}
				if e := settleCall(t, r, user, a, settleMode); e != nil {
					return e
				}
			}
			for _, key := range []string{"metrics:" + id, "daily:" + today()} {
				m := read[Metrics](t, key)
				if key == "metrics:"+id {
					m.trackDay(today(), dateAgo(1), status == 200)
				}
				if m.SuccessCalls == 0 && m.Errors == 0 {
					m.SuccessCalls = m.Calls
					m.SuccessMicros = m.Micros
				}
				if status == 200 {
					m.SuccessCalls++
					m.SuccessMicros += elapsed
				}
				m.Calls++
				m.Last = status
				m.Micros += elapsed
				if status != 200 {
					m.Errors++
				}
				if e := put(t, key, m); e != nil {
					return e
				}
			}
			if user.Name != "" {
				fail := 0
				if status != 200 {
					fail = 1
				}
				if ruleKey != "" {
					rule := read[KeyRule](t, "rule:"+ruleKey)
					rule.Calls++
					rule.Errors += fail
					rule.Last = stamp()
					if e := put(t, "rule:"+ruleKey, rule); e != nil {
						return e
					}
				}
				if e := activity(t, user.Name, 1, fail, 0, 0); e != nil {
					return e
				}
				k := "calls:" + user.Name
				if e := put(t, k, read[int](t, k)+1); e != nil {
					return e
				}
				if e := usageEvent(t, user, fmt.Sprintf("%s · %d · %d ms", id, status, elapsed/1000)); e != nil {
					return e
				}
			}
			if e := countLive(t, requestRegion(r), status); e != nil {
				return e
			}
			if e := observe(t, id, status, elapsed); e != nil {
				return e
			}
			if status >= 500 {
				return event(t, "audit", fmt.Sprintf("%s · %d · %s", id, status, reqID))
			}
			return nil
		}); err != nil {
			if err == errPayment {
				recordAPIObs(id, 402, elapsed)
				mcpErr(w, 402, req.ID, -32002, err.Error())
				return
			}
			recordAPIObs(id, 500, elapsed)
			mcpErr(w, 500, req.ID, -32000, "统计写入失败")
			return
		}
		recordAPIObs(id, status, elapsed)
		var text string
		if s, ok := data.(string); ok {
			text = s
		} else if b, err := json.MarshalIndent(data, "", "  "); err == nil {
			text = string(b)
		} else {
			text = fmt.Sprint(data)
		}
		mcpReply(w, 200, req.ID, map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": text},
			},
			"isError": status != 200,
		}, nil)
	default:
		mcpErr(w, 400, req.ID, -32601, "不支持的方法: "+req.Method)
	}
}

func aiToolsExport(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "openai"
	}
	if format != "openai" && format != "anthropic" {
		jsonReply(w, 400, "format 仅支持 openai 或 anthropic")
		return
	}
	limit := 50
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil {
			if n == 0 {
				limit = 500
			} else if n > 0 {
				limit = min(n, 500)
			}
		}
	}
	var items []API
	if err := db.View(func(t *bolt.Tx) error {
		u := current(t, r)
		_, ruleKey, _, _ := requestKeyContext(t, r)
		items = mcpToolList(t, r, u, ruleKey, false)
		return nil
	}); err != nil {
		jsonReply(w, 503, "数据库暂不可用")
		return
	}
	if len(items) > limit {
		items = items[:limit]
	}
	tools := make([]map[string]any, 0, len(items))
	for _, a := range items {
		schema := toolSchema(a)
		desc := toolDescription(a)
		if format == "anthropic" {
			tools = append(tools, map[string]any{
				"name":         a.ID,
				"description":  desc,
				"input_schema": schema,
			})
		} else {
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        a.ID,
					"description": desc,
					"parameters":  schema,
				},
			})
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Robots-Tag", "noindex")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"version": releaseVersion,
		"site":    base,
		"format":  format,
		"count":   len(tools),
		"tools":   tools,
	})
}
