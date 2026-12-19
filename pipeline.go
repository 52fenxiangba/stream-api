package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type PipeStep struct {
	ID      string `json:"id"`
	Extract string `json:"extract,omitempty"`
	Prefix  string `json:"prefix,omitempty"`
	Suffix  string `json:"suffix,omitempty"`
}

type Pipeline struct {
	ID, Name, Desc, Sample string
	Steps                  []PipeStep
	Public                 bool
	Updated                string
}

var pipelineIDRE = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{1,31}$")

func savePipelineAction(t *bolt.Tx, r *http.Request) error {
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	id := strings.ToLower(f("id"))
	name := f("name")
	desc := f("desc")
	sample := f("sample")
	if id == "pipe" || id == "multi" || !pipelineIDRE.MatchString(id) || name == "" || len([]rune(name)) > 32 || len([]rune(desc)) > 200 || len(sample) > 1024 {
		return fmt.Errorf("请检查编排 ID、名称、说明或示例")
	}
	var steps []PipeStep
	rawSteps := f("steps")
	if rawSteps != "" {
		if err := json.Unmarshal([]byte(rawSteps), &steps); err != nil {
			return fmt.Errorf("步骤 JSON 格式错误")
		}
	} else {
		ids := r.PostForm["step_id"]
		extracts := r.PostForm["step_extract"]
		prefixes := r.PostForm["step_prefix"]
		suffixes := r.PostForm["step_suffix"]
		for i, sid := range ids {
			sid = strings.TrimSpace(sid)
			if sid == "" {
				continue
			}
			st := PipeStep{ID: sid}
			if i < len(extracts) {
				st.Extract = strings.TrimSpace(extracts[i])
			}
			if i < len(prefixes) {
				st.Prefix = prefixes[i]
			}
			if i < len(suffixes) {
				st.Suffix = suffixes[i]
			}
			steps = append(steps, st)
		}
	}
	if len(steps) < 2 || len(steps) > 5 {
		return fmt.Errorf("编排步骤数须在 2 到 5 步之间")
	}
	for _, st := range steps {
		if st.ID == "pipe" || st.ID == "multi" {
			return fmt.Errorf("编排步骤不可嵌套调用 pipe 或 multi")
		}
		a, ok := findAPI(t, st.ID)
		if !ok || a.Upload || a.closed() || missing(a) {
			return fmt.Errorf("步骤接口 %s 不存在、未配置或为上传型接口", st.ID)
		}
		if len(st.Extract) > 120 || len(st.Prefix) > 200 || len(st.Suffix) > 200 {
			return fmt.Errorf("步骤提取路径或前后缀过长")
		}
	}
	p := Pipeline{
		ID:      id,
		Name:    name,
		Desc:    desc,
		Sample:  sample,
		Steps:   steps,
		Public:  f("public") == "1",
		Updated: stamp(),
	}
	return put(t, "pipeline:"+id, p)
}

func delPipelineAction(t *bolt.Tx, r *http.Request) error {
	id := strings.TrimSpace(r.PostFormValue("id"))
	if id == "" {
		return fmt.Errorf("缺少编排 ID")
	}
	return t.Bucket([]byte("site")).Delete([]byte("pipeline:" + id))
}

func extractPipeValue(data any, path string) (string, error) {
	cur := data
	if path != "" {
		if _, isMap := cur.(map[string]any); !isMap {
			if _, isArr := cur.([]any); !isArr {
				if b, err := json.Marshal(cur); err == nil && len(b) > 0 && (b[0] == '{' || b[0] == '[') {
					var normalized any
					if json.Unmarshal(b, &normalized) == nil {
						cur = normalized
					}
				}
			}
		}
		for _, part := range strings.Split(path, ".") {
			switch typed := cur.(type) {
			case map[string]any:
				val, ok := typed[part]
				if !ok {
					return "", fmt.Errorf("提取字段 %s 不存在", path)
				}
				cur = val
			case []any:
				idx, err := strconv.Atoi(part)
				if err != nil || idx < 0 || idx >= len(typed) {
					return "", fmt.Errorf("提取索引 %s 无效", path)
				}
				cur = typed[idx]
			default:
				return "", fmt.Errorf("无法从标量结果中提取 %s", path)
			}
		}
	}
	switch v := cur.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v), nil
		}
		return string(b), nil
	}
}

func recordCallOutcome(t *bolt.Tx, r *http.Request, user User, ruleKey, reqID string, a API, status int, elapsed int64, mode string) error {
	if status == 200 {
		if e := settleCall(t, r, user, a, mode); e != nil {
			return e
		}
	}
	for _, key := range []string{"metrics:" + a.ID, "daily:" + today()} {
		m := read[Metrics](t, key)
		if key == "metrics:"+a.ID {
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
		if e := usageEvent(t, user, fmt.Sprintf("%s · %d · %d ms", a.ID, status, elapsed/1000)); e != nil {
			return e
		}
	}
	if e := countLive(t, requestRegion(r), status); e != nil {
		return e
	}
	if e := observe(t, a.ID, status, elapsed); e != nil {
		return e
	}
	if status >= 500 {
		return event(t, "audit", fmt.Sprintf("%s · %d · %s", a.ID, status, reqID))
	}
	return nil
}

// Report the final transaction result only. Batch may retry its callback.
func settlementFailure(w http.ResponseWriter, reqID, kind string, err error) {
	code, msg := http.StatusInternalServerError, "结算写入失败，请凭请求 ID 核对后再试"
	if err == errPayment {
		code, msg = http.StatusPaymentRequired, errPayment.Error()
	}
	log.Printf("%s settlement failed request_id=%s status=%d: %v", kind, reqID, code, err)
	jsonReply(w, code, msg)
}

func pipeCall(w http.ResponseWriter, r *http.Request) {
	reqID := newRequestID()
	w, trace, finish := startTrace(w, reqID, "pipe")
	defer finish()
	var req struct {
		Name  string     `json:"name"`
		Q     string     `json:"q"`
		Steps []PipeStep `json:"steps"`
	}
	if r.Method == "GET" {
		req.Name = strings.TrimSpace(r.URL.Query().Get("name"))
		req.Q = r.URL.Query().Get("q")
		if req.Name == "" {
			writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
			jsonReply(w, 400, "GET 方式仅支持调用已保存的公开编排 ?name=...")
			return
		}
	} else {
		body, err := io.ReadAll(io.LimitReader(r.Body, (128<<10)+1))
		if err != nil || len(body) > 128<<10 {
			writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
			jsonReply(w, 400, "请求体过大或读取失败")
			return
		}
		// 恢复 body 供 verifyKeySignature 读取
		_ = r.Body.Close()
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		d := json.NewDecoder(strings.NewReader(string(body)))
		if d.Decode(&req) != nil {
			writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
			jsonReply(w, 400, "请输入有效的编排 JSON 对象")
			return
		}
	}
	if len(req.Q) > 4096 {
		writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
		jsonReply(w, 400, "q 最多 4096 字节")
		return
	}

	var user User
	var ruleKey, mode, rawKey string
	var apis []API
	var resolvedModes []string
	var releases []func()
	var rl RateLimitInfo
	defer func() {
		for _, fn := range releases {
			if fn != nil {
				fn()
			}
		}
	}()

	var preStatus int
	var preMsg string

	e := db.Update(func(t *bolt.Tx) error {
		if settings(t).Maintenance {
			return errMaintenance
		}
		user = current(t, r)
		_, ruleKey, _, rawKey = requestKeyContext(t, r)
		if rawKey != "" && user.Name == "" {
			preStatus, preMsg = 401, "密钥无效"
			return nil
		}
		if ruleKey != "" {
			if err := verifyKeySignature(keyRule(t, ruleKey), r); err != nil {
				return err
			}
		}
		if req.Name != "" {
			p := read[Pipeline](t, "pipeline:"+req.Name)
			if p.ID == "" || (!p.Public && !user.Admin) {
				preStatus, preMsg = 404, "编排不存在或未公开"
				return nil
			}
			req.Steps = p.Steps
		}
		if len(req.Steps) < 2 || len(req.Steps) > 5 {
			preStatus, preMsg = 400, "编排步骤数须在 2 到 5 步之间"
			return nil
		}
		if err := callToken(t, r, user, false); err != nil {
			return err
		}
		mode = effectivePaymentMode(t, r, user)
		apis = make([]API, len(req.Steps))
		resolvedModes = make([]string, len(req.Steps))
		for i, st := range req.Steps {
			if st.ID == "pipe" || st.ID == "multi" {
				preStatus, preMsg = 400, "编排步骤不可递归调用 pipe 或 multi"
				return nil
			}
			a, ok := findAPI(t, st.ID)
			if !ok || a.closed() {
				preStatus, preMsg = 404, "步骤接口不存在或已停用: "+st.ID
				return nil
			}
			if missing(a) {
				preStatus, preMsg = 503, "步骤接口未配置数据源: "+st.ID
				return nil
			}
			if a.Upload {
				preStatus, preMsg = 400, "编排暂不支持上传型接口: "+st.ID
				return nil
			}
			if user.Name != "" && !keyPermitted(t, r, st.ID) {
				return errRestricted
			}
			if paused(t, st.ID) {
				return errPaused
			}
			if !a.eligible(user) {
				preStatus, preMsg = 403, a.Access()+"，当前等级无权使用: "+st.ID
				return nil
			}
			if a.Fee > 0 {
				rel, actual, ok := reservePaidFlightMode(t, r, user, a, mode)
				if !ok {
					preStatus, preMsg = 402, errPayment.Error()
					return nil
				}
				releases = append(releases, rel)
				resolvedModes[i] = actual
			}
			apis[i] = a
		}
		if err := cleanExpired(t); err != nil {
			return err
		}
		var err error
		rl, err = reserveN(t, r, user, len(req.Steps))
		return err
	})

	writeGatewayHeaders(w, reqID, rl, "")
	if code := tokenStatus(e); code != 0 {
		jsonReply(w, code, e.Error())
		return
	}
	if e == errSignature {
		jsonReply(w, 401, e.Error())
		return
	}
	if e == errRestricted {
		jsonReply(w, 403, e.Error())
		return
	}
	if e == errPaused || e == errMaintenance {
		jsonReply(w, 503, e.Error())
		return
	}
	if e == errQuota {
		w.Header().Set("Retry-After", fmt.Sprint(max(int64(1), rl.Reset-time.Now().Unix())))
		jsonReply(w, 429, e.Error())
		return
	}
	if e != nil {
		jsonReply(w, 500, "编排预检失败")
		return
	}
	if preStatus != 0 {
		jsonReply(w, preStatus, preMsg)
		return
	}

	type stepTrace struct {
		ID   string `json:"id"`
		Code int    `json:"code"`
		Data any    `json:"data"`
		Ms   int64  `json:"ms"`
	}
	traces := make([]stepTrace, 0, len(req.Steps))
	elapsedList := make([]int64, 0, len(req.Steps))
	cur := req.Q
	var finalData any
	failedIdx := -1
	failedCode := 200

	for i, st := range req.Steps {
		a := apis[i]
		inputQ := st.Prefix + cur + st.Suffix
		stepStart := time.Now()
		var data any
		var status int
		if len(inputQ) > 4096 {
			data, status = "编排中间结果超过 4096 字节限制", 400
		} else {
			data, status = executeTextAPI(r.Context(), a, inputQ, r)
		}
		elapsed := time.Since(stepStart).Microseconds()
		elapsedList = append(elapsedList, elapsed)
		traces = append(traces, stepTrace{ID: st.ID, Code: status, Data: data, Ms: elapsed / 1000})
		recordAPIObs(st.ID, status, elapsed)
		if status != 200 {
			failedIdx = i
			failedCode = status
			finalData = data
			break
		}
		nextCur, err := extractPipeValue(data, st.Extract)
		if err != nil {
			failedIdx = i
			failedCode = 400
			finalData = err.Error()
			traces[len(traces)-1].Code = 400
			traces[len(traces)-1].Data = err.Error()
			break
		}
		cur = nextCur
		finalData = data
	}

	for i, tr := range traces {
		trace.step(tr.ID, tr.Code, elapsedList[i])
	}
	if err := db.Batch(func(t *bolt.Tx) error {
		for i, tr := range traces {
			settleMode := resolvedModes[i]
			if settleMode == "" {
				settleMode = mode
			}
			if err := recordCallOutcome(t, r, user, ruleKey, reqID, apis[i], tr.Code, elapsedList[i], settleMode); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		settlementFailure(w, reqID, "pipe", err)
		return
	}

	if failedIdx >= 0 {
		jsonReply(w, failedCode, map[string]any{
			"failed_step": failedIdx,
			"error":       finalData,
			"steps":       traces,
		})
		return
	}
	jsonReply(w, 200, map[string]any{
		"final": finalData,
		"steps": traces,
	})
}

func multiCall(w http.ResponseWriter, r *http.Request) {
	reqID := newRequestID()
	w, trace, finish := startTrace(w, reqID, "multi")
	defer finish()
	body, err := io.ReadAll(io.LimitReader(r.Body, (256<<10)+1))
	if err != nil || len(body) > 256<<10 {
		writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
		jsonReply(w, 400, "请求体过大或读取失败")
		return
	}
	_ = r.Body.Close()
	r.Body = io.NopCloser(strings.NewReader(string(body)))

	type multiItem struct {
		ID string `json:"id"`
		Q  string `json:"q"`
	}
	var payload struct {
		ID       string      `json:"id"`
		Items    []string    `json:"items"`
		Requests []multiItem `json:"requests"`
	}
	if json.Unmarshal(body, &payload) != nil {
		writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
		jsonReply(w, 400, "请输入有效的批量 JSON 请求")
		return
	}
	var reqs []multiItem
	if payload.ID != "" && len(payload.Items) > 0 && len(payload.Requests) == 0 {
		if len(payload.Items) > 30 {
			writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
			jsonReply(w, 400, "单接口批量最多支持 30 项")
			return
		}
		for _, q := range payload.Items {
			reqs = append(reqs, multiItem{ID: payload.ID, Q: q})
		}
	} else if len(payload.Requests) > 0 && payload.ID == "" && len(payload.Items) == 0 {
		if len(payload.Requests) > 20 {
			writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
			jsonReply(w, 400, "混合批量最多支持 20 项")
			return
		}
		reqs = payload.Requests
	} else {
		writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
		jsonReply(w, 400, "请二选一提供 {id, items} 或 {requests}")
		return
	}
	for _, it := range reqs {
		if len(it.Q) > 4096 {
			writeGatewayHeaders(w, reqID, RateLimitInfo{}, "")
			jsonReply(w, 400, "单条 q 最多 4096 字节")
			return
		}
	}

	var user User
	var ruleKey, mode, rawKey string
	var apis = make([]API, len(reqs))
	var resolvedModes = make([]string, len(reqs))
	var releases []func()
	var rl RateLimitInfo
	defer func() {
		for _, fn := range releases {
			if fn != nil {
				fn()
			}
		}
	}()
	var preStatus int
	var preMsg string

	e := db.Update(func(t *bolt.Tx) error {
		if settings(t).Maintenance {
			return errMaintenance
		}
		user = current(t, r)
		_, ruleKey, _, rawKey = requestKeyContext(t, r)
		if rawKey != "" && user.Name == "" {
			preStatus, preMsg = 401, "密钥无效"
			return nil
		}
		if ruleKey != "" {
			if err := verifyKeySignature(keyRule(t, ruleKey), r); err != nil {
				return err
			}
		}
		if err := callToken(t, r, user, false); err != nil {
			return err
		}
		mode = effectivePaymentMode(t, r, user)
		for i, it := range reqs {
			if it.ID == "pipe" || it.ID == "multi" {
				preStatus, preMsg = 400, "批量请求不可嵌套调用 pipe 或 multi"
				return nil
			}
			a, ok := findAPI(t, it.ID)
			if !ok || a.closed() {
				preStatus, preMsg = 404, "接口不存在或已停用: "+it.ID
				return nil
			}
			if missing(a) {
				preStatus, preMsg = 503, "接口未配置数据源: "+it.ID
				return nil
			}
			if a.Upload {
				preStatus, preMsg = 400, "批量网关暂不支持上传型接口: "+it.ID
				return nil
			}
			if user.Name != "" && !keyPermitted(t, r, it.ID) {
				return errRestricted
			}
			if paused(t, it.ID) {
				return errPaused
			}
			if !a.eligible(user) {
				preStatus, preMsg = 403, a.Access()+"，当前等级无权使用: "+it.ID
				return nil
			}
			if a.Fee > 0 {
				rel, actual, ok := reservePaidFlightMode(t, r, user, a, mode)
				if !ok {
					preStatus, preMsg = 402, errPayment.Error()
					return nil
				}
				releases = append(releases, rel)
				resolvedModes[i] = actual
			}
			apis[i] = a
		}
		if err := cleanExpired(t); err != nil {
			return err
		}
		var err error
		rl, err = reserveN(t, r, user, len(reqs))
		return err
	})

	writeGatewayHeaders(w, reqID, rl, "")
	if code := tokenStatus(e); code != 0 {
		jsonReply(w, code, e.Error())
		return
	}
	if e == errSignature {
		jsonReply(w, 401, e.Error())
		return
	}
	if e == errRestricted {
		jsonReply(w, 403, e.Error())
		return
	}
	if e == errPaused || e == errMaintenance {
		jsonReply(w, 503, e.Error())
		return
	}
	if e == errQuota {
		w.Header().Set("Retry-After", fmt.Sprint(max(int64(1), rl.Reset-time.Now().Unix())))
		jsonReply(w, 429, e.Error())
		return
	}
	if e != nil {
		jsonReply(w, 500, "批量预检失败")
		return
	}
	if preStatus != 0 {
		jsonReply(w, preStatus, preMsg)
		return
	}

	type multiResult struct {
		Index int    `json:"index"`
		ID    string `json:"id"`
		Code  int    `json:"code"`
		Data  any    `json:"data"`
		Ms    int64  `json:"ms"`
	}
	results := make([]multiResult, len(reqs))
	elapsedList := make([]int64, len(reqs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, it := range reqs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			st := time.Now()
			data, status := executeTextAPI(r.Context(), apis[i], it.Q, r)
			el := time.Since(st).Microseconds()
			elapsedList[i] = el
			results[i] = multiResult{Index: i, ID: it.ID, Code: status, Data: data, Ms: el / 1000}
			recordAPIObs(it.ID, status, el)
		})
	}
	wg.Wait()

	okCount := 0
	for i, res := range results {
		trace.step(res.ID, res.Code, elapsedList[i])
		if res.Code == 200 {
			okCount++
		}
	}
	if err := db.Batch(func(t *bolt.Tx) error {
		for i, res := range results {
			settleMode := resolvedModes[i]
			if settleMode == "" {
				settleMode = mode
			}
			if err := recordCallOutcome(t, r, user, ruleKey, reqID, apis[i], res.Code, elapsedList[i], settleMode); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		settlementFailure(w, reqID, "multi", err)
		return
	}

	jsonReply(w, 200, map[string]any{
		"total":     len(results),
		"succeeded": okCount,
		"failed":    len(results) - okCount,
		"results":   results,
	})
}

func pipelinesSorted(t *bolt.Tx) []Pipeline {
	rows := scan[Pipeline](t, "pipeline:")
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

func usablePipeAPIs(t *bolt.Tx) []API {
	var out []API
	for _, a := range definitions(t) {
		if !a.Upload && !a.closed() && !missing(a) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b API) int { return strings.Compare(a.ID, b.ID) })
	return out
}
