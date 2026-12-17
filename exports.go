package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/url"
	"strings"
)

type docMap = map[string]any

const paymentHelp = "收费接口只选一种方式，次数包传 X-Use-Pack: 1，试用传 X-Use-Trial: 1，授权传 X-Use-Pass: 1，按量扣费须用主密钥并传 X-Use-Balance: 1 和 X-Max-Fee（单次上限，分）。可用方式见接口详情。"

func apiExports(w http.ResponseWriter, r *http.Request) {
	var items []API
	name := ""
	if e := db.View(func(t *bolt.Tx) error {
		name = settings(t).Name
		for _, a := range list(t) {
			if a.ID == "title" || a.ID == "favicon" || a.ID == "dns" || a.ID == "ssl" {
				if !trusted("SITE_DOMAINS", a.Sample) {
					a.Sample = strings.TrimSpace(strings.Split(env("SITE_DOMAINS"), ",")[0])
				}
			}
			if !a.closed() && !a.Missing && !a.NoIndex {
				items = append(items, a)
			}
		}
		return nil
	}); e != nil {
		http.Error(w, "无法导出", 500)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.TrimPrefix(r.URL.Path, "/")+`"`)
	if r.URL.Path == "/apis.md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprintf(w, "# %s · 接口文档\n\n%s · 共 %d 项。使用 X-API-Key 鉴权，"+paymentHelp+"响应包含 code、data。\n", name, base, len(items))
		for _, a := range items {
			method := "GET 或 POST JSON"
			if a.Upload {
				method = "POST multipart/form-data，file 为图片"
			}
			fmt.Fprintf(w, "\n## %s · %s\n\n%s\n\n%s · %s · %s\n\n参数 q：%s\n\n示例值 %q\n\n[在线调试](%s/docs/%s)\n", a.Group, a.Name, a.Desc, method, "/v1/"+a.ID, a.Access(), a.Field, a.Sample, base, a.ID)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	paths := docMap{}
	collection := []docMap{}
	for _, a := range items {
		path := "/v1/" + a.ID
		description := a.Desc + " · " + a.Access() + " · " + a.Field
		params := []docMap{}
		headers := []docMap{}
		if a.Fee > 0 {
			description += " · " + paymentHelp
			for _, mode := range []string{"Pack", "Trial", "Pass", "Balance"} {
				params = append(params, docMap{"name": "X-Use-" + mode, "in": "header", "required": false, "schema": docMap{"type": "string", "enum": []string{"1"}}})
			}
			params = append(params, docMap{"name": "X-Max-Fee", "in": "header", "description": "仅按量扣费时必填，单位分", "schema": docMap{"type": "integer", "minimum": 1}})
			headers = append(headers, docMap{"key": "X-Use-Pack", "value": "1"})
		}
		if a.Fee > 0 || a.VIP || a.SuperOnly {
			headers = append(headers, docMap{"key": "X-API-Key", "value": "{{apiKey}}"})
		}
		req := docMap{"method": "GET", "description": description, "url": "{{baseUrl}}" + path + "?q=" + url.QueryEscape(a.Sample), "header": headers}
		ops := docMap{}
		for _, method := range []string{"get", "post"} {
			if method == "get" && a.Upload {
				continue
			}
			op := docMap{"summary": a.Name, "description": description, "tags": []string{a.Group}, "operationId": method + "_" + a.ID, "responses": docMap{"200": docMap{"description": "成功", "content": docMap{"application/json": docMap{"schema": docMap{"$ref": "#/components/schemas/Result"}}}}, "default": docMap{"description": "请求失败，查看 code 和 data"}}}
			if a.VIP || a.SuperOnly || a.Fee > 0 {
				op["security"] = []docMap{{"ApiKey": []string{}}}
			}
			if len(params) > 0 {
				op["parameters"] = params
			}
			q := docMap{"type": "string", "example": a.Sample, "description": a.Field}
			if method == "get" {
				op["parameters"] = append(params, docMap{"name": "q", "in": "query", "schema": q})
			} else {
				fields := docMap{"q": q}
				schema := docMap{"type": "object", "properties": fields}
				mime := "application/json"
				if a.Upload {
					mime = "multipart/form-data"
					fields["file"] = docMap{"type": "string", "format": "binary"}
					schema["required"] = []string{"file"}
					req["method"] = "POST"
					req["url"] = "{{baseUrl}}" + path
					req["body"] = docMap{"mode": "formdata", "formdata": []docMap{{"key": "q", "type": "text", "value": a.Sample}, {"key": "file", "type": "file", "src": nil}}}
				}
				op["requestBody"] = docMap{"required": true, "content": docMap{mime: docMap{"schema": schema}}}
			}
			ops[method] = op
		}
		paths[path] = ops
		collection = append(collection, docMap{"name": a.Group + " · " + a.Name, "request": req})
	}
	enc := json.NewEncoder(w)
	if r.URL.Path == "/postman.json" {
		enc.Encode(docMap{"info": docMap{"name": name, "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"}, "variable": []docMap{{"key": "baseUrl", "value": base}, {"key": "apiKey", "value": ""}}, "item": collection})
		return
	}
	enc.Encode(docMap{"openapi": "3.0.3", "info": docMap{"title": name, "version": releaseVersion}, "servers": []docMap{{"url": base}}, "paths": paths, "components": docMap{"securitySchemes": docMap{"ApiKey": docMap{"type": "apiKey", "in": "header", "name": "X-API-Key"}}, "schemas": docMap{"Result": docMap{"type": "object", "properties": docMap{"code": docMap{"type": "integer"}, "data": docMap{"nullable": true}}}}}})
}
