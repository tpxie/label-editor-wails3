package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"
)

func mcpHeaders(token string) map[string]string {
	h := map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return h
}

func mcpRawCall(t *testing.T, client *http.Client, baseURL, token string, payload any) (*http.Response, []byte) {
	t.Helper()
	return doReq(t, client, "POST", baseURL+"/mcp", payload, mcpHeaders(token))
}

func mcpToolCallResult(t *testing.T, client *http.Client, baseURL, token, name string, args map[string]any) map[string]any {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      float64(1),
		"method":  "tools/call",
		"params":  map[string]any{"name": name, "arguments": args},
	}
	res, data := mcpRawCall(t, client, baseURL, token, req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("mcp tool %s http status %d: %s", name, res.StatusCode, data)
	}
	var rpc map[string]any
	if err := json.Unmarshal(data, &rpc); err != nil {
		t.Fatalf("mcp tool %s bad json: %v\n%s", name, err, data)
	}
	if rpc["error"] != nil {
		t.Fatalf("mcp tool %s rpc error: %v", name, rpc["error"])
	}
	result, ok := rpc["result"].(map[string]any)
	if !ok {
		t.Fatalf("mcp tool %s missing result: %s", name, data)
	}
	return result
}

func mcpCallJSON(t *testing.T, client *http.Client, baseURL, token, name string, args map[string]any) (any, string) {
	t.Helper()
	result := mcpToolCallResult(t, client, baseURL, token, name, args)
	content := result["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	if isErr, _ := result["isError"].(bool); isErr {
		return nil, text
	}
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, text
	}
	return parsed, text
}

func mcpCallMap(t *testing.T, client *http.Client, baseURL, token, name string, args map[string]any) map[string]any {
	t.Helper()
	v, text := mcpCallJSON(t, client, baseURL, token, name, args)
	if v == nil {
		t.Fatalf("mcp tool %s returned error: %s", name, text)
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("mcp tool %s expected object, got %T: %s", name, v, text)
	}
	return m
}

func TestMcpConfigAuthAndProtocol(t *testing.T) {
	srv, ts, _ := setupTestApp(t)
	client := ts.Client()
	base := ts.URL

	// 配置接口
	res, data := doReq(t, client, "GET", base+"/api/mcp/config", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("get mcp config failed: %d %s", res.StatusCode, data)
	}
	cfg := jsonMap(t, data)
	if cfg["enabled"] != true || cfg["tokenSource"] != "generated" || cfg["endpointPath"] != "/mcp" || cfg["transport"] != "streamable-http" {
		t.Fatalf("unexpected mcp config: %v", cfg)
	}
	if cfg["serverName"] != "label-editor" {
		t.Fatalf("serverName wrong: %v", cfg["serverName"])
	}
	token, _ := cfg["token"].(string)
	if len(token) != 48 {
		t.Fatalf("generated token length = %d, want 48", len(token))
	}
	if !strings.HasPrefix(cfg["endpointUrl"].(string), "http://127.0.0.1:3000/mcp") {
		t.Fatalf("endpointUrl wrong: %v", cfg["endpointUrl"])
	}
	tools := cfg["tools"].([]any)
	if len(tools) != 23 {
		t.Fatalf("tools count = %d, want 23", len(tools))
	}
	toolSet := map[string]bool{}
	for _, x := range tools {
		toolSet[x.(string)] = true
	}
	for _, name := range []string{
		"get_guide", "list_templates", "get_template", "create_template", "update_template", "delete_template",
		"duplicate_template", "reorder_templates", "list_template_versions", "restore_template_version", "export_template_json",
		"import_template_json", "list_data_sources", "get_data_source", "save_data_source", "import_csv_data_source",
		"delete_data_source", "list_uploads", "upload_image", "render_label_image", "print_label",
		"list_print_jobs", "retry_print_job",
	} {
		if !toolSet[name] {
			t.Errorf("missing mcp tool %s", name)
		}
	}

	// 未授权 / 错误令牌
	res, data = mcpRawCall(t, client, base, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") == "" || !strings.Contains(string(data), "-32001") {
		t.Fatalf("expected 401 with WWW-Authenticate, got %d %s hdr=%v", res.StatusCode, data, res.Header)
	}
	res, data = mcpRawCall(t, client, base, "wrong-token", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if res.StatusCode != 401 || !strings.Contains(string(data), "-32001") {
		t.Fatalf("expected 401 for wrong token, got %d %s", res.StatusCode, data)
	}
	// 非 POST
	res, data = doReq(t, client, "GET", base+"/mcp", nil, mcpHeaders(token))
	if res.StatusCode != 405 || res.Header.Get("Allow") != "POST" || !strings.Contains(string(data), "-32000") {
		t.Fatalf("expected 405 Allow POST, got %d %s", res.StatusCode, data)
	}

	// initialize
	res, data = mcpRawCall(t, client, base, token, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}},
	})
	if res.StatusCode != 200 {
		t.Fatalf("initialize failed: %d %s", res.StatusCode, data)
	}
	var initResp map[string]any
	_ = json.Unmarshal(data, &initResp)
	initResult := initResp["result"].(map[string]any)
	if initResult["protocolVersion"] != "2025-03-26" || initResult["serverInfo"].(map[string]any)["name"] != "label-editor" {
		t.Fatalf("initialize result wrong: %v", initResult)
	}
	if _, ok := initResult["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatalf("tools capability missing: %v", initResult)
	}

	// notifications/initialized -> 202 empty
	res, data = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if res.StatusCode != 202 || len(data) != 0 {
		t.Fatalf("notification expected 202 empty, got %d len=%d", res.StatusCode, len(data))
	}

	// ping
	res, data = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "id": "p1", "method": "ping"})
	if res.StatusCode != 200 || !strings.Contains(string(data), `"id":"p1"`) {
		t.Fatalf("ping failed: %d %s", res.StatusCode, data)
	}

	// tools/list
	res, data = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if res.StatusCode != 200 {
		t.Fatalf("tools/list failed: %d %s", res.StatusCode, data)
	}
	var listResp map[string]any
	_ = json.Unmarshal(data, &listResp)
	toolList := listResp["result"].(map[string]any)["tools"].([]any)
	if len(toolList) != 23 {
		t.Fatalf("tools/list count = %d", len(toolList))
	}
	firstTool := toolList[0].(map[string]any)
	if firstTool["name"] != "get_guide" || firstTool["inputSchema"].(map[string]any)["type"] != "object" {
		t.Fatalf("first tool wrong: %v", firstTool)
	}
	// create_template schema 必填 name
	var createTool map[string]any
	for _, x := range toolList {
		tm := x.(map[string]any)
		if tm["name"] == "create_template" {
			createTool = tm
		}
	}
	reqs := createTool["inputSchema"].(map[string]any)["required"].([]any)
	if len(reqs) != 1 || reqs[0] != "name" {
		t.Fatalf("create_template required schema wrong: %v", createTool)
	}

	// 未知方法 / 未知工具
	res, data = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "unknown/method"})
	if res.StatusCode != 200 || !strings.Contains(string(data), "-32601") {
		t.Fatalf("unknown method expected -32601, got %d %s", res.StatusCode, data)
	}
	res, data = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "no_such_tool", "arguments": map[string]any{}}})
	if res.StatusCode != 200 || !strings.Contains(string(data), "-32602") || !strings.Contains(string(data), "Tool no_such_tool not found") {
		t.Fatalf("unknown tool expected -32602, got %d %s", res.StatusCode, data)
	}
	// 解析错误
	res, data = doReq(t, client, "POST", base+"/mcp", []byte("{bad json"), mcpHeaders(token))
	if res.StatusCode != 400 || !strings.Contains(string(data), "-32700") {
		t.Fatalf("parse error expected 400 -32700, got %d %s", res.StatusCode, data)
	}

	// 开关关闭 -> 403
	res, data = doReq(t, client, "PUT", base+"/api/mcp/config", map[string]any{"enabled": false}, nil)
	if res.StatusCode != 200 || jsonMap(t, data)["enabled"] != false {
		t.Fatalf("disable mcp failed: %d %s", res.StatusCode, data)
	}
	res, data = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if res.StatusCode != 403 || !strings.Contains(string(data), "MCP 接口已在「打印设置」中关闭") {
		t.Fatalf("expected 403 when disabled, got %d %s", res.StatusCode, data)
	}
	res, data = doReq(t, client, "PUT", base+"/api/mcp/config", map[string]any{"enabled": true}, nil)
	if res.StatusCode != 200 || jsonMap(t, data)["enabled"] != true {
		t.Fatalf("enable mcp failed: %d %s", res.StatusCode, data)
	}

	// 重新生成令牌：旧令牌立即失效
	res, data = doReq(t, client, "PUT", base+"/api/mcp/config", map[string]any{"regenerateToken": true}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("regenerate token failed: %d %s", res.StatusCode, data)
	}
	newToken := jsonMap(t, data)["token"].(string)
	if newToken == token || len(newToken) != 48 {
		t.Fatalf("token not regenerated: old=%s new=%s", token, newToken)
	}
	res, _ = mcpRawCall(t, client, base, token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if res.StatusCode != 401 {
		t.Fatalf("old token should be invalid after regenerate, got %d", res.StatusCode)
	}
	res, data = mcpRawCall(t, client, base, newToken, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if res.StatusCode != 200 {
		t.Fatalf("new token should work: %d %s", res.StatusCode, data)
	}

	// 环境变量令牌：优先于页面生成，且不能轮换
	srv.mcp.envToken = "env-mcp-token-1234567890"
	res, data = doReq(t, client, "GET", base+"/api/mcp/config", nil, nil)
	cfg2 := jsonMap(t, data)
	if cfg2["tokenSource"] != "env" || cfg2["token"] != "env-mcp-token-1234567890" {
		t.Fatalf("env token config wrong: %v", cfg2)
	}
	res, data = mcpRawCall(t, client, base, "env-mcp-token-1234567890", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if res.StatusCode != 200 {
		t.Fatalf("env token should work: %d %s", res.StatusCode, data)
	}
	res, data = doReq(t, client, "PUT", base+"/api/mcp/config", map[string]any{"regenerateToken": true}, nil)
	if res.StatusCode != 400 || !strings.Contains(string(data), "MCP_API_KEY") {
		t.Fatalf("env token regenerate should fail 400, got %d %s", res.StatusCode, data)
	}
}

func TestMcpToolsEndToEnd(t *testing.T) {
	_, ts, calls := setupTestApp(t)
	client := ts.Client()
	base := ts.URL
	// 通过配置接口读取当前令牌
	res, data := doReq(t, client, "GET", base+"/api/mcp/config", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("get mcp config failed")
	}
	token := jsonMap(t, data)["token"].(string)

	// get_guide
	guideRes := mcpToolCallResult(t, client, base, token, "get_guide", nil)
	guideText := guideRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(guideText, "标签工坊 MCP 使用指南") {
		t.Fatalf("guide content wrong")
	}

	// 初始模板/数据源/图片列表
	tplList, _ := mcpCallJSON(t, client, base, token, "list_templates", nil)
	if len(tplList.([]any)) != 0 {
		t.Fatalf("templates should be empty")
	}
	dsList, _ := mcpCallJSON(t, client, base, token, "list_data_sources", nil)
	if len(dsList.([]any)) != 0 {
		t.Fatalf("datasources should be empty")
	}
	upList, _ := mcpCallJSON(t, client, base, token, "list_uploads", nil)
	if len(upList.([]any)) != 0 {
		t.Fatalf("uploads should be empty")
	}

	// upload_image
	dataURL := testPNGBase64(t)
	upRes := mcpCallMap(t, client, base, token, "upload_image", map[string]any{
		"filename":   "mcp-logo.png",
		"dataBase64": dataURL,
	})
	upload := upRes["upload"].(map[string]any)
	logoURL := upload["url"].(string)
	if !strings.HasPrefix(logoURL, "/uploads/") || upload["width"].(float64) != 4 || upload["height"].(float64) != 4 || upload["mime"] != "image/png" {
		t.Fatalf("upload result wrong: %v", upRes)
	}
	// 上传错误
	_, text := mcpCallJSON(t, client, base, token, "upload_image", map[string]any{"dataBase64": "not-base64!"})
	if !strings.Contains(text, "dataBase64 不是有效的 base64 图片数据") {
		t.Fatalf("expected upload error, got %s", text)
	}
	upList, _ = mcpCallJSON(t, client, base, token, "list_uploads", nil)
	if len(upList.([]any)) != 1 {
		t.Fatalf("uploads count should be 1")
	}

	// create_template（空白 page）
	created := mcpCallMap(t, client, base, token, "create_template", map[string]any{
		"name": "MCP测试模板", "category": "接口测试", "page": map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
	})
	if created["message"] != "模板已创建" {
		t.Fatalf("create message wrong: %v", created)
	}
	tpl := created["template"].(map[string]any)
	tplID := tpl["id"].(float64)
	if tpl["name"] != "MCP测试模板" || tpl["category"] != "接口测试" || tpl["objectCount"].(float64) != 0 || tpl["versionCount"].(float64) != 1 {
		t.Fatalf("created template wrong: %v", tpl)
	}
	// create_template 校验失败（缺少 name 或非法文档）
	_, text = mcpCallJSON(t, client, base, token, "create_template", map[string]any{"name": "坏文档", "doc": map[string]any{"page": map[string]any{"widthMm": 1}, "objects": "x"}})
	if !strings.Contains(text, "标签文档校验失败：") || !strings.Contains(text, "doc.page.heightMm") {
		t.Fatalf("expected strict doc error, got %s", text)
	}
	// create_template 引用不存在的图片
	_, text = mcpCallJSON(t, client, base, token, "create_template", map[string]any{
		"name": "缺图模板",
		"doc": map[string]any{
			"page": map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
			"objects": []any{
				map[string]any{"id": "i1", "type": "image", "x": 1, "y": 1, "w": 10, "h": 10, "src": "/uploads/missing.png", "fit": "contain", "threshold": 128, "dither": true, "invert": false},
			},
		},
	})
	if !strings.Contains(text, "以下图片文件不存在，请先用 upload_image 上传：/uploads/missing.png") {
		t.Fatalf("expected missing image error, got %s", text)
	}

	// save_data_source 新建 + 更新
	dsSaved := mcpCallMap(t, client, base, token, "save_data_source", map[string]any{
		"name": "MCP数据", "columns": []any{"名称", "编号"},
		"rows": []any{
			map[string]any{"名称": "张三", "编号": "A001"},
			map[string]any{"名称": "李四", "编号": "A002"},
		},
	})
	if dsSaved["message"] != "数据源已创建" {
		t.Fatalf("save ds message wrong: %v", dsSaved)
	}
	dsSummary := dsSaved["dataSource"].(map[string]any)
	dsID := dsSummary["id"].(float64)
	if dsSummary["rowCount"].(float64) != 2 {
		t.Fatalf("ds rowCount wrong: %v", dsSummary)
	}
	dsUpdated := mcpCallMap(t, client, base, token, "save_data_source", map[string]any{"id": dsID, "name": "MCP数据改名"})
	if dsUpdated["message"] != "数据源已更新" || dsUpdated["dataSource"].(map[string]any)["name"] != "MCP数据改名" || dsUpdated["dataSource"].(map[string]any)["rowCount"].(float64) != 2 {
		t.Fatalf("update ds wrong: %v", dsUpdated)
	}
	dsGet := mcpCallMap(t, client, base, token, "get_data_source", map[string]any{"id": dsID, "limit": 1, "offset": 1})
	if dsGet["totalRows"].(float64) != 2 || len(dsGet["rows"].([]any)) != 1 || dsGet["rows"].([]any)[0].(map[string]any)["名称"] != "李四" {
		t.Fatalf("get ds pagination wrong: %v", dsGet)
	}
	// import_csv_data_source
	csvDs := mcpCallMap(t, client, base, token, "import_csv_data_source", map[string]any{"name": "CSV数据", "csv": "列1,列2\nx,y\n"})
	if csvDs["message"] != "CSV 数据源已创建" || csvDs["dataSource"].(map[string]any)["rowCount"].(float64) != 1 {
		t.Fatalf("import csv ds wrong: %v", csvDs)
	}
	csvDsID := csvDs["dataSource"].(map[string]any)["id"].(float64)
	delDs, _ := mcpCallJSON(t, client, base, token, "delete_data_source", map[string]any{"id": csvDsID})
	if delDs.(map[string]any)["ok"] != true {
		t.Fatalf("delete csv ds failed")
	}

	// update_template 严格校验 + 图片存在性 + 历史版本
	doc := map[string]any{
		"page": map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
		"objects": []any{
			map[string]any{"id": "t1", "type": "text", "x": 4.0, "y": 4.0, "w": 40.0, "h": 8.0, "rotation": 0.0, "content": "姓名：{{名称}}", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25, "align": "left", "valign": "middle", "wrap": true},
			map[string]any{"id": "b1", "type": "barcode", "x": 4.0, "y": 16.0, "w": 40.0, "h": 12.0, "rotation": 0.0, "symbology": "code128", "content": "{{编号}}", "humanReadable": true},
			map[string]any{"id": "i1", "type": "image", "x": 46.0, "y": 20.0, "w": 10.0, "h": 10.0, "rotation": 0.0, "src": logoURL, "fit": "contain", "threshold": 128.0, "dither": true, "invert": false},
		},
	}
	upd := mcpCallMap(t, client, base, token, "update_template", map[string]any{"id": tplID, "doc": doc})
	updTpl := upd["template"].(map[string]any)
	if upd["message"] != "模板已更新" || updTpl["objectCount"].(float64) != 3 || updTpl["versionCount"].(float64) != 2 {
		t.Fatalf("update template wrong: %v", upd)
	}
	_, text = mcpCallJSON(t, client, base, token, "update_template", map[string]any{"id": tplID})
	if !strings.Contains(text, "请至少提供 name、category、doc 之一") {
		t.Fatalf("expected empty update error, got %s", text)
	}
	_, text = mcpCallJSON(t, client, base, token, "update_template", map[string]any{"id": 999999, "name": "x"})
	if !strings.Contains(text, "模板不存在") {
		t.Fatalf("expected missing template error, got %s", text)
	}
	// 复制模板
	dup, _ := mcpCallJSON(t, client, base, token, "duplicate_template", map[string]any{"id": tplID})
	dupTpl := dup.(map[string]any)
	if dupTpl["name"] != "MCP测试模板 副本" || dupTpl["objectCount"].(float64) != 3 {
		t.Fatalf("duplicate template wrong: %v", dupTpl)
	}
	dupID := dupTpl["id"].(float64)
	// 历史版本列表与回滚
	versAny, _ := mcpCallJSON(t, client, base, token, "list_template_versions", map[string]any{"templateId": tplID})
	vers := versAny.([]any)
	if len(vers) != 2 {
		t.Fatalf("versions count = %d", len(vers))
	}
	latestVer := vers[0].(map[string]any)
	oldVer := vers[1].(map[string]any)
	if latestVer["isCurrent"] != true || latestVer["objectCount"].(float64) != 3 {
		t.Fatalf("latest version wrong: %v", latestVer)
	}
	restored, _ := mcpCallJSON(t, client, base, token, "restore_template_version", map[string]any{"templateId": tplID, "versionId": oldVer["id"]})
	if restored.(map[string]any)["message"] != "已恢复到指定版本" || restored.(map[string]any)["template"].(map[string]any)["objectCount"].(float64) != 0 {
		t.Fatalf("restore old version wrong: %v", restored)
	}
	restored2 := mcpCallMap(t, client, base, token, "restore_template_version", map[string]any{"templateId": tplID, "versionId": latestVer["id"]})
	if restored2["template"].(map[string]any)["objectCount"].(float64) != 3 {
		t.Fatalf("restore back wrong: %v", restored2)
	}
	_, text = mcpCallJSON(t, client, base, token, "restore_template_version", map[string]any{"templateId": tplID, "versionId": 999999})
	if !strings.Contains(text, "历史版本不存在") {
		t.Fatalf("expected version missing error, got %s", text)
	}

	// get_template / list_templates 搜索
	tplGet := mcpCallMap(t, client, base, token, "get_template", map[string]any{"id": tplID})
	if tplGet["name"] != "MCP测试模板" || len(tplGet["doc"].(map[string]any)["objects"].([]any)) != 3 {
		t.Fatalf("get template wrong: %v", tplGet)
	}
	filteredAny, _ := mcpCallJSON(t, client, base, token, "list_templates", map[string]any{"q": "MCP测试", "category": "接口测试"})
	filtered := filteredAny.([]any)
	if len(filtered) != 2 {
		t.Fatalf("list templates filter should match source + duplicate, got %v", filtered)
	}
	// 按不存在分类筛选为空
	emptyAny, _ := mcpCallJSON(t, client, base, token, "list_templates", map[string]any{"category": "不存在的分类"})
	if len(emptyAny.([]any)) != 0 {
		t.Fatalf("category filter should be empty")
	}

	// export_template_json
	exported := mcpCallMap(t, client, base, token, "export_template_json", map[string]any{"templateId": tplID})
	if exported["filename"] != "tsc-MCP测试模板.json" {
		t.Fatalf("export filename wrong: %v", exported["filename"])
	}
	exportJSON := exported["json"].(map[string]any)
	if exportJSON["format"] != "tsc-label-template" || exportJSON["version"].(float64) != 1 || exportJSON["name"] != "MCP测试模板" {
		t.Fatalf("export json wrong: %v", exportJSON)
	}
	imagesObj := exportJSON["images"].(map[string]any)
	imgEntry, ok := imagesObj[logoURL].(map[string]any)
	if !ok || imgEntry["mime"] != "image/png" || !strings.HasPrefix(imgEntry["data"].(string), "data:image/png;base64,") {
		t.Fatalf("export images wrong: %v", imagesObj)
	}

	// import_template_json：内嵌图片重新落盘并改写 src
	importJSON := cloneJSONAny(t, exportJSON).(map[string]any)
	importJSON["name"] = "MCP导入模板"
	imported := mcpCallMap(t, client, base, token, "import_template_json", map[string]any{"template": importJSON})
	impTpl := imported["template"].(map[string]any)
	if imported["message"] != "模板已导入" || impTpl["name"] != "MCP导入模板" || impTpl["objectCount"].(float64) != 3 {
		t.Fatalf("import template wrong: %v", imported)
	}
	impObjs := impTpl["doc"].(map[string]any)["objects"].([]any)
	newLogoURL := impObjs[2].(map[string]any)["src"].(string)
	if !strings.HasPrefix(newLogoURL, "/uploads/") || newLogoURL == logoURL {
		t.Fatalf("import should rewrite image src, got %q (orig %q)", newLogoURL, logoURL)
	}
	res, imgBytes := doReq(t, client, "GET", base+newLogoURL, nil, nil)
	if res.StatusCode != 200 || len(imgBytes) == 0 {
		t.Fatalf("imported image not served: %d", res.StatusCode)
	}
	upList, _ = mcpCallJSON(t, client, base, token, "list_uploads", nil)
	if len(upList.([]any)) != 2 {
		t.Fatalf("uploads should be 2 after import, got %d", len(upList.([]any)))
	}

	// render_label_image：单张成功
	renderRes := mcpToolCallResult(t, client, base, token, "render_label_image", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "recordRange": "1", "sequenceStart": 7, "scale": 1,
	})
	if isErr, _ := renderRes["isError"].(bool); isErr {
		t.Fatalf("render failed: %v", renderRes)
	}
	rc := renderRes["content"].([]any)
	if len(rc) != 2 {
		t.Fatalf("render content count = %d", len(rc))
	}
	var summary map[string]any
	_ = json.Unmarshal([]byte(rc[0].(map[string]any)["text"].(string)), &summary)
	if summary["widthPx"].(float64) != 480 || summary["heightPx"].(float64) != 320 || summary["dpi"].(float64) != 203 || summary["templateName"] != "MCP测试模板" {
		t.Fatalf("render summary wrong: %v", summary)
	}
	imgContent := rc[1].(map[string]any)
	if imgContent["type"] != "image" || imgContent["mimeType"] != "image/png" {
		t.Fatalf("render image content wrong: %v", imgContent)
	}
	imgBytes, err := base64.StdEncoding.DecodeString(imgContent["data"].(string))
	if err != nil {
		t.Fatalf("render image base64 invalid: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(imgBytes))
	if err != nil || cfg.Width != 480 || cfg.Height != 320 {
		t.Fatalf("render png invalid: %v %dx%d", err, cfg.Width, cfg.Height)
	}
	// 多张拒绝
	_, text = mcpCallJSON(t, client, base, token, "render_label_image", map[string]any{"templateId": tplID, "dataSourceId": dsID})
	if !strings.Contains(text, "render_label_image 仅支持单张标签（当前会生成 2 张）") {
		t.Fatalf("expected single label render error, got %s", text)
	}
	// 未绑定数据源时占位符替换为空 -> 条码空错误
	_, text = mcpCallJSON(t, client, base, token, "render_label_image", map[string]any{"templateId": tplID})
	if !strings.Contains(text, "条码对象处理失败：条码内容为空") {
		t.Fatalf("expected empty barcode render error, got %s", text)
	}

	// print_label -> 队列 -> 模拟发送器；绝不调用真实打印机
	printRes := mcpCallMap(t, client, base, token, "print_label", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "recordRange": "1", "copies": 1, "sequenceStart": 7,
	})
	if printRes["message"] != "打印任务已提交" {
		t.Fatalf("print_label message wrong: %v", printRes)
	}
	jobMap := printRes["job"].(map[string]any)
	jobID := jobMap["id"].(float64)
	if jobMap["status"] != "queued" && jobMap["status"] != "sent" && jobMap["status"] != "done" {
		t.Fatalf("job status wrong: %v", jobMap)
	}
	select {
	case call := <-calls:
		if call.printer != "Test TSC 203" {
			t.Fatalf("unexpected stub printer: %q", call.printer)
		}
		s := string(call.data)
		if !strings.Contains(s, "SIZE 60 mm,40 mm") || !strings.Contains(s, "BARCODE ") {
			t.Fatalf("printed TSPL missing content")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("mcp print job did not reach stub sender")
	}
	// 等状态 done，并通过 list_print_jobs 查询
	deadline := time.Now().Add(3 * time.Second)
	var jobsAny any
	for time.Now().Before(deadline) {
		jobsAny, _ = mcpCallJSON(t, client, base, token, "list_print_jobs", map[string]any{"limit": 5})
		arr, _ := jobsAny.([]any)
		if len(arr) > 0 {
			if st, _ := arr[0].(map[string]any)["status"].(string); st == "done" {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	jobs := jobsAny.([]any)
	if len(jobs) != 1 || jobs[0].(map[string]any)["status"] != "done" || jobs[0].(map[string]any)["id"].(float64) != jobID {
		t.Fatalf("list_print_jobs wrong: %v", jobs)
	}
	// retry_print_job
	retryRes := mcpCallMap(t, client, base, token, "retry_print_job", map[string]any{"jobId": jobID})
	if retryRes["message"] != "已创建重试任务" {
		t.Fatalf("retry message wrong: %v", retryRes)
	}
	newJob := retryRes["job"].(map[string]any)
	if newJob["id"].(float64) == jobID {
		t.Fatalf("retry should create new job")
	}
	select {
	case <-calls:
	case <-time.After(3 * time.Second):
		t.Fatalf("retry job did not reach stub sender")
	}

	// delete_template / delete_data_source
	delTpl, _ := mcpCallJSON(t, client, base, token, "delete_template", map[string]any{"id": dupID})
	if delTpl.(map[string]any)["ok"] != true {
		t.Fatalf("delete duplicate failed")
	}
	_, text = mcpCallJSON(t, client, base, token, "get_template", map[string]any{"id": dupID})
	if !strings.Contains(text, "模板不存在") {
		t.Fatalf("deleted template should not exist, got %s", text)
	}
	delDs, _ = mcpCallJSON(t, client, base, token, "delete_data_source", map[string]any{"id": dsID})
	if delDs.(map[string]any)["ok"] != true {
		t.Fatalf("delete ds failed")
	}
	_, text = mcpCallJSON(t, client, base, token, "get_data_source", map[string]any{"id": dsID})
	if !strings.Contains(text, "数据源不存在") {
		t.Fatalf("deleted ds should not exist, got %s", text)
	}
}

func cloneJSONAny(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMcpExternalListener(t *testing.T) {
	srv, ts, _ := setupTestApp(t)
	if err := srv.StartMCP("127.0.0.1:0"); err != nil {
		t.Fatalf("start mcp listener failed: %v", err)
	}
	client := ts.Client()
	res, data := doReq(t, client, "GET", ts.URL+"/api/mcp/config", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("config failed: %d %s", res.StatusCode, data)
	}
	cfg := jsonMap(t, data)
	endpoint := cfg["endpointUrl"].(string)
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") || !strings.HasSuffix(endpoint, "/mcp") || endpoint == "http://127.0.0.1:3000/mcp" {
		t.Fatalf("actual endpointUrl wrong: %q", endpoint)
	}
	token := cfg["token"].(string)
	// 使用独立 HTTP 客户端直接访问外部 MCP 监听端口
	resp, body := doReq(t, http.DefaultClient, "POST", endpoint, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "external", "version": "1"}},
	}, mcpHeaders(token))
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"serverInfo"`) {
		t.Fatalf("external mcp initialize failed: %d %s", resp.StatusCode, body)
	}
}
