package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func createTemplateForTest(t *testing.T, client *http.Client, base, name string, doc map[string]any) any {
	t.Helper()
	body := map[string]any{"name": name, "widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203}
	if doc != nil {
		body = map[string]any{"name": name, "category": "测试", "doc": doc}
	}
	res, data := doReq(t, client, "POST", base+"/api/templates", body, nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create template %s failed: %d %s", name, res.StatusCode, data)
	}
	return jsonMap(t, data)["id"]
}

func TestTemplateReorderAPI(t *testing.T) {
	_, ts, _ := setupTestApp(t)
	client := ts.Client()
	base := ts.URL

	idA := createTemplateForTest(t, client, base, "A", nil)
	idB := createTemplateForTest(t, client, base, "B", nil)
	idC := createTemplateForTest(t, client, base, "C", nil)

	listNames := func(qs string) []string {
		t.Helper()
		res, data := doReq(t, client, "GET", base+"/api/templates"+qs, nil, nil)
		if res.StatusCode != 200 {
			t.Fatalf("list templates failed: %d %s", res.StatusCode, data)
		}
		var names []string
		for _, item := range jsonArray(t, data) {
			m := item.(map[string]any)
			if _, ok := m["sortOrder"]; !ok {
				t.Fatalf("template summary missing sortOrder: %v", m)
			}
			names = append(names, m["name"].(string))
		}
		return names
	}

	// 新模板排在最前面
	got := strings.Join(listNames(""), ",")
	if got != "C,B,A" {
		t.Fatalf("initial order = %s, want C,B,A", got)
	}
	if got2 := strings.Join(listNames("?q=C"), ","); got2 != "C" {
		t.Fatalf("filtered order = %s", got2)
	}

	// 整体重排
	res, data := doReq(t, client, "POST", base+"/api/templates/reorder", map[string]any{"ids": []any{idA, idB, idC}}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("reorder failed: %d %s", res.StatusCode, data)
	}
	reorderResp := jsonMap(t, data)
	if reorderResp["ok"] != true {
		t.Fatalf("reorder response wrong: %v", reorderResp)
	}
	orderArr := reorderResp["order"].([]any)
	if len(orderArr) != 3 || jsonNumToStr(orderArr[0]) != jsonNumToStr(idA) || jsonNumToStr(orderArr[1]) != jsonNumToStr(idB) || jsonNumToStr(orderArr[2]) != jsonNumToStr(idC) {
		t.Fatalf("reorder response order wrong: %v", orderArr)
	}
	if got := strings.Join(listNames(""), ","); got != "A,B,C" {
		t.Fatalf("order after full reorder = %s, want A,B,C", got)
	}

	// 部分重排：只传 A、C，占据原槽位，B 位置不变
	res, data = doReq(t, client, "POST", base+"/api/templates/reorder", map[string]any{"ids": []any{idC, idA}}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("partial reorder failed: %d %s", res.StatusCode, data)
	}
	partOrder := jsonMap(t, data)["order"].([]any)
	if len(partOrder) != 3 || jsonNumToStr(partOrder[0]) != jsonNumToStr(idC) || jsonNumToStr(partOrder[1]) != jsonNumToStr(idB) || jsonNumToStr(partOrder[2]) != jsonNumToStr(idA) {
		t.Fatalf("partial reorder response wrong: %v", partOrder)
	}
	if got := strings.Join(listNames(""), ","); got != "C,B,A" {
		t.Fatalf("order after partial reorder = %s, want C,B,A", got)
	}

	// 重排后新建模板仍排在最前
	createTemplateForTest(t, client, base, "D", nil)
	if got := strings.Join(listNames(""), ","); got != "D,C,B,A" {
		t.Fatalf("new template after reorder should be first, got %s", got)
	}

	// 参数校验
	badCases := []struct {
		body map[string]any
		code int
		msg  string
	}{
		{map[string]any{}, 400, "请提供按新顺序排列的模板 ID 数组 ids"},
		{map[string]any{"ids": []any{}}, 400, "请提供按新顺序排列的模板 ID 数组 ids"},
		{map[string]any{"ids": "x"}, 400, "请提供按新顺序排列的模板 ID 数组 ids"},
		{map[string]any{"ids": []any{idA, idA}}, 400, "排序列表包含重复的模板 ID"},
		{map[string]any{"ids": []any{0}}, 400, "模板 ID 无效"},
		{map[string]any{"ids": []any{1.5}}, 400, "模板 ID 无效"},
		{map[string]any{"ids": []any{"abc"}}, 400, "模板 ID 无效"},
		{map[string]any{"ids": []any{999999}}, 404, "模板不存在：999999"},
	}
	for _, tc := range badCases {
		res, data := doReq(t, client, "POST", base+"/api/templates/reorder", tc.body, nil)
		if res.StatusCode != tc.code || !strings.Contains(string(data), tc.msg) {
			t.Errorf("reorder %v -> %d %s, want %d containing %q", tc.body, res.StatusCode, data, tc.code, tc.msg)
		}
	}
	tooMany := make([]any, 2001)
	for i := range tooMany {
		tooMany[i] = i + 1
	}
	res, data = doReq(t, client, "POST", base+"/api/templates/reorder", map[string]any{"ids": tooMany}, nil)
	if res.StatusCode != 400 || !strings.Contains(string(data), "排序列表过长") {
		t.Errorf("too many ids: %d %s", res.StatusCode, data)
	}
}

func TestExportAndPrintRotationAPI(t *testing.T) {
	srv, ts, calls := setupTestApp(t)
	client := ts.Client()
	base := ts.URL

	doc := map[string]any{
		"page": map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0},
		"objects": []any{
			map[string]any{"id": "t1", "type": "text", "x": 5.0, "y": 5.0, "w": 30.0, "h": 8.0, "rotation": 0.0, "content": "HELLO", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25, "align": "left", "valign": "middle", "wrap": true},
		},
	}
	tplID := createTemplateForTest(t, client, base, "旋转测试", doc)

	// 图片导出：0/180 保持宽高，90/270 交换宽高；未传 rotation 默认 0
	imageCases := []struct {
		rot    any
		hasRot bool
		w, h   string
	}{
		{0, false, "480", "320"},
		{0, true, "480", "320"},
		{90, true, "320", "480"},
		{180, true, "480", "320"},
		{270, true, "320", "480"},
	}
	for _, tc := range imageCases {
		body := map[string]any{"templateId": tplID, "copies": 1, "scale": 1}
		if tc.hasRot {
			body["rotation"] = tc.rot
		}
		res, data := doReq(t, client, "POST", base+"/api/export/image", body, nil)
		if res.StatusCode != 200 {
			t.Fatalf("image export rotation=%v failed: %d %s", tc.rot, res.StatusCode, data)
		}
		if res.Header.Get("X-Image-Width") != tc.w || res.Header.Get("X-Image-Height") != tc.h {
			t.Fatalf("image rotation=%v headers = %s x %s, want %s x %s", tc.rot, res.Header.Get("X-Image-Width"), res.Header.Get("X-Image-Height"), tc.w, tc.h)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("image rotation=%v decode failed: %v", tc.rot, err)
		}
		w, _ := strconv.Atoi(tc.w)
		h, _ := strconv.Atoi(tc.h)
		if cfg.Width != w || cfg.Height != h {
			t.Fatalf("image rotation=%v png = %dx%d, want %dx%d", tc.rot, cfg.Width, cfg.Height, w, h)
		}
	}

	// 非法旋转角
	for _, endpoint := range []string{"/api/export/image", "/api/export/pdf", "/api/print"} {
		body := map[string]any{"templateId": tplID, "copies": 1, "rotation": 45}
		res, data := doReq(t, client, "POST", base+endpoint, body, nil)
		if res.StatusCode != 400 || !strings.Contains(string(data), "整张标签旋转角度必须为 0 / 90 / 180 / 270 之一") {
			t.Fatalf("%s invalid rotation -> %d %s", endpoint, res.StatusCode, data)
		}
	}

	// PDF 旋转 90：页面尺寸交换为 40 x 60 mm
	res, data := doReq(t, client, "POST", base+"/api/export/pdf", map[string]any{"templateId": tplID, "copies": 1, "rotation": 90}, nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("pdf rotation failed: %d %s", res.StatusCode, data)
	}
	mbRe := regexp.MustCompile(`/MediaBox\s*\[\s*0\s+0\s+([0-9.]+)\s+([0-9.]+)\s*\]`)
	mb := mbRe.FindSubmatch(data)
	if mb == nil {
		t.Fatalf("pdf MediaBox not found in output")
	}
	pw, _ := strconv.ParseFloat(string(mb[1]), 64)
	ph, _ := strconv.ParseFloat(string(mb[2]), 64)
	wantPW := 40 * 72 / 25.4
	wantPH := 60 * 72 / 25.4
	if math.Abs(pw-wantPW) > 0.5 || math.Abs(ph-wantPH) > 0.5 {
		t.Fatalf("pdf page size = %.2f x %.2f pt, want %.2f x %.2f", pw, ph, wantPW, wantPH)
	}

	// 打印旋转 90：记录 rotation，摘要带旋转说明，TSPL SIZE 宽高互换
	res, data = doReq(t, client, "POST", base+"/api/print", map[string]any{"templateId": tplID, "copies": 1, "rotation": 90}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("print rotation failed: %d %s", res.StatusCode, data)
	}
	job := jsonMap(t, data)
	jobID := job["id"]
	if job["rotation"].(float64) != 90 {
		t.Fatalf("job rotation = %v, want 90", job["rotation"])
	}
	if !strings.Contains(job["payloadSummary"].(string), "整张旋转 90°") {
		t.Fatalf("job summary missing rotation note: %v", job["payloadSummary"])
	}
	select {
	case call := <-calls:
		s := string(call.data)
		if !strings.Contains(s, "SIZE 40 mm,60 mm") || strings.Contains(s, "SIZE 60 mm,40 mm") {
			t.Fatalf("rotated TSPL SIZE wrong: %s", s[:minInt(len(s), 200)])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("rotated print job did not reach stub sender")
	}
	waitJobStatus(t, client, base, jobID, "done")

	// 任务详情保留 rotation；重试沿用旋转角度与载荷
	res, data = doReq(t, client, "GET", base+"/api/print-jobs/"+jsonNumToStr(jobID), nil, nil)
	if res.StatusCode != 200 || jsonMap(t, data)["rotation"].(float64) != 90 {
		t.Fatalf("job detail rotation wrong: %d %s", res.StatusCode, data)
	}
	res, data = doReq(t, client, "POST", base+"/api/print-jobs/"+jsonNumToStr(jobID)+"/retry", map[string]any{}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("retry rotated job failed: %d %s", res.StatusCode, data)
	}
	retryJob := jsonMap(t, data)
	if retryJob["rotation"].(float64) != 90 || !strings.Contains(retryJob["payloadSummary"].(string), "整张旋转 90°") {
		t.Fatalf("retry job lost rotation: %v", retryJob)
	}
	select {
	case call := <-calls:
		if !strings.Contains(string(call.data), "SIZE 40 mm,60 mm") {
			t.Fatalf("retry payload not rotated")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("retry rotated job did not reach stub sender")
	}
	waitJobStatus(t, client, base, retryJob["id"], "done")

	// 原载荷丢失时按参数重新生成，也必须沿用旋转角度
	if err := os.Remove(srv.queue.jobFileFor(int64(jobID.(float64)))); err != nil {
		t.Fatalf("remove original payload failed: %v", err)
	}
	res, data = doReq(t, client, "POST", base+"/api/print-jobs/"+jsonNumToStr(jobID)+"/retry", map[string]any{}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("regenerate rotated retry failed: %d %s", res.StatusCode, data)
	}
	regenJob := jsonMap(t, data)
	if regenJob["rotation"].(float64) != 90 || !strings.Contains(regenJob["payloadSummary"].(string), "整张旋转 90°") {
		t.Fatalf("regenerated retry lost rotation: %v", regenJob)
	}
	select {
	case call := <-calls:
		if !strings.Contains(string(call.data), "SIZE 40 mm,60 mm") {
			t.Fatalf("regenerated retry payload not rotated")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("regenerated rotated retry did not reach stub sender")
	}
	waitJobStatus(t, client, base, regenJob["id"], "done")

	// 360 规范化到 0
	res, data = doReq(t, client, "POST", base+"/api/print", map[string]any{"templateId": tplID, "copies": 1, "rotation": 360}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("print rotation 360 failed: %d %s", res.StatusCode, data)
	}
	zeroJob := jsonMap(t, data)
	if zeroJob["rotation"].(float64) != 0 || strings.Contains(zeroJob["payloadSummary"].(string), "整张旋转") {
		t.Fatalf("360 rotation should normalize to 0: %v", zeroJob)
	}
	select {
	case call := <-calls:
		if !strings.Contains(string(call.data), "SIZE 60 mm,40 mm") {
			t.Fatalf("zero rotation payload SIZE wrong")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("zero rotation job did not reach stub sender")
	}
	waitJobStatus(t, client, base, zeroJob["id"], "done")
}

func TestMcpRotationAndReorder(t *testing.T) {
	_, ts, calls := setupTestApp(t)
	client := ts.Client()
	base := ts.URL
	res, data := doReq(t, client, "GET", base+"/api/mcp/config", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("get mcp config failed: %d %s", res.StatusCode, data)
	}
	token := jsonMap(t, data)["token"].(string)

	createTpl := func(name string) float64 {
		t.Helper()
		m := mcpCallMap(t, client, base, token, "create_template", map[string]any{
			"name": name, "category": "排序测试", "page": map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
		})
		return m["template"].(map[string]any)["id"].(float64)
	}
	id1 := createTpl("MCP一")
	id2 := createTpl("MCP二")
	id3 := createTpl("MCP三")

	listIDs := func() []float64 {
		t.Helper()
		arrAny, _ := mcpCallJSON(t, client, base, token, "list_templates", map[string]any{"category": "排序测试"})
		arr := arrAny.([]any)
		out := make([]float64, 0, len(arr))
		for _, x := range arr {
			out = append(out, x.(map[string]any)["id"].(float64))
		}
		return out
	}
	idsEqual := func(got []float64, want ...float64) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}
	if got := listIDs(); !idsEqual(got, id3, id2, id1) {
		t.Fatalf("mcp initial list order = %v, want [%v %v %v]", got, id3, id2, id1)
	}

	// reorder_templates：部分重排占据原槽位
	reord := mcpCallMap(t, client, base, token, "reorder_templates", map[string]any{"ids": []any{id1, id3}})
	if reord["message"] != "模板顺序已更新" {
		t.Fatalf("reorder message wrong: %v", reord)
	}
	orderArr := reord["order"].([]any)
	if len(orderArr) != 3 || orderArr[0].(float64) != id1 || orderArr[1].(float64) != id2 || orderArr[2].(float64) != id3 {
		t.Fatalf("reorder order wrong: %v", orderArr)
	}
	if got := listIDs(); !idsEqual(got, id1, id2, id3) {
		t.Fatalf("mcp order after reorder = %v", got)
	}
	_, text := mcpCallJSON(t, client, base, token, "reorder_templates", map[string]any{"ids": []any{999999}})
	if !strings.Contains(text, "模板不存在：999999") {
		t.Fatalf("expected reorder missing error, got %s", text)
	}
	_, text = mcpCallJSON(t, client, base, token, "reorder_templates", map[string]any{"ids": []any{id1, id1}})
	if !strings.Contains(text, "排序列表包含重复的模板 ID") {
		t.Fatalf("expected reorder duplicate error, got %s", text)
	}

	// 给 id1 写入文本对象用于渲染与打印旋转
	doc := map[string]any{
		"page": map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0},
		"objects": []any{
			map[string]any{"id": "t1", "type": "text", "x": 4.0, "y": 4.0, "w": 30.0, "h": 8.0, "rotation": 0.0, "content": "HELLO", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25, "align": "left", "valign": "middle", "wrap": true},
			map[string]any{"id": "b1", "type": "barcode", "x": 4.0, "y": 16.0, "w": 40.0, "h": 10.0, "rotation": 0.0, "symbology": "code128", "content": "SN12345", "humanReadable": true},
		},
	}
	mcpCallMap(t, client, base, token, "update_template", map[string]any{"id": id1, "doc": doc})

	// render_label_image 支持 rotation
	renderRes := mcpToolCallResult(t, client, base, token, "render_label_image", map[string]any{
		"templateId": id1, "scale": 1, "rotation": 90,
	})
	if isErr, _ := renderRes["isError"].(bool); isErr {
		t.Fatalf("render rotation failed: %v", renderRes)
	}
	rc := renderRes["content"].([]any)
	var summary map[string]any
	_ = json.Unmarshal([]byte(rc[0].(map[string]any)["text"].(string)), &summary)
	if summary["widthPx"].(float64) != 320 || summary["heightPx"].(float64) != 480 || summary["rotation"].(float64) != 90 {
		t.Fatalf("render rotation summary wrong: %v", summary)
	}
	imgBytes, err := base64.StdEncoding.DecodeString(rc[1].(map[string]any)["data"].(string))
	if err != nil {
		t.Fatalf("render rotation png base64 invalid: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(imgBytes))
	if err != nil || cfg.Width != 320 || cfg.Height != 480 {
		t.Fatalf("render rotation png = %v %dx%d", err, cfg.Width, cfg.Height)
	}
	renderRes = mcpToolCallResult(t, client, base, token, "render_label_image", map[string]any{"templateId": id1, "scale": 1})
	_ = json.Unmarshal([]byte(renderRes["content"].([]any)[0].(map[string]any)["text"].(string)), &summary)
	if summary["widthPx"].(float64) != 480 || summary["heightPx"].(float64) != 320 || summary["rotation"].(float64) != 0 {
		t.Fatalf("render default summary wrong: %v", summary)
	}
	_, text = mcpCallJSON(t, client, base, token, "render_label_image", map[string]any{"templateId": id1, "scale": 1, "rotation": 45})
	if !strings.Contains(text, "整张标签旋转角度必须为 0 / 90 / 180 / 270 之一") {
		t.Fatalf("expected invalid rotation error, got %s", text)
	}

	// print_label 支持 rotation（走模拟发送器，绝不调用真实打印机）
	printRes := mcpCallMap(t, client, base, token, "print_label", map[string]any{
		"templateId": id1, "copies": 1, "rotation": 90,
	})
	jobMap := printRes["job"].(map[string]any)
	if jobMap["rotation"].(float64) != 90 || !strings.Contains(jobMap["payloadSummary"].(string), "整张旋转 90°") {
		t.Fatalf("mcp print rotation job wrong: %v", jobMap)
	}
	select {
	case call := <-calls:
		if !strings.Contains(string(call.data), "SIZE 40 mm,60 mm") {
			t.Fatalf("mcp rotated print payload SIZE wrong")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("mcp rotated print job did not reach stub sender")
	}
	waitJobStatus(t, client, base, jobMap["id"], "done")
}
