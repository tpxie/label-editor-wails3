package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type printCall struct {
	printer string
	data    []byte
}

func setupTestApp(t *testing.T) (*Server, *httptest.Server, chan printCall) {
	t.Helper()
	dir := t.TempDir()
	cfg := &Config{
		DataDir:   dir,
		UploadDir: filepath.Join(dir, "uploads"),
		JobDir:    filepath.Join(dir, "jobs"),
		DBPath:    filepath.Join(dir, "label-editor.db"),
	}
	for _, d := range []string{cfg.DataDir, cfg.UploadDir, cfg.JobDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	origList, origDefault, origSend := listSystemPrinters, getSystemDefaultPrinter, sendRawPrint
	t.Cleanup(func() {
		listSystemPrinters = origList
		getSystemDefaultPrinter = origDefault
		sendRawPrint = origSend
	})
	listSystemPrinters = func() ([]PrinterInfo, error) {
		return []PrinterInfo{{Name: "Test TSC 203", IsDefault: true}, {Name: "Mock Printer"}}, nil
	}
	getSystemDefaultPrinter = func() string { return "Test TSC 203" }
	sendRawPrint = func(printerName string, data []byte) error {
		t.Errorf("测试期间不应调用真实打印机：%s", printerName)
		return errors.New("unexpected real printer call")
	}

	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	calls := make(chan printCall, 16)
	srv.queue.sender = func(printerName string, data []byte) error {
		cp := append([]byte(nil), data...)
		calls <- printCall{printer: printerName, data: cp}
		return nil
	}
	srv.Start()
	t.Cleanup(srv.Close)

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, calls
}

func doReq(t *testing.T, client *http.Client, method, url string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case []byte:
			reader = bytes.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(b)
			if headers == nil {
				headers = map[string]string{}
			}
			if _, ok := headers["Content-Type"]; !ok {
				headers["Content-Type"] = "application/json"
			}
		}
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, data
}

func jsonMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, data)
	}
	return m
}

func jsonArray(t *testing.T, data []byte) []any {
	t.Helper()
	var a []any
	if err := json.Unmarshal(data, &a); err != nil {
		t.Fatalf("invalid json array: %v\n%s", err, data)
	}
	return a
}

func waitJobStatus(t *testing.T, client *http.Client, base string, id any, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var last map[string]any
	for time.Now().Before(deadline) {
		res, data := doReq(t, client, "GET", base+"/api/print-jobs/"+jsonNumToStr(id), nil, nil)
		if res.StatusCode == 200 {
			last = jsonMap(t, data)
			if last["status"] == want {
				return last
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("job did not reach status %q, last=%v", want, last)
	return nil
}

func jsonNumToStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAPIEndToEnd(t *testing.T) {
	_, ts, calls := setupTestApp(t)
	client := ts.Client()
	base := ts.URL

	// 静态页面与已移除的登录接口
	res, data := doReq(t, client, "GET", base+"/", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(string(data), "标签工坊") {
		t.Fatalf("index page failed: %d", res.StatusCode)
	}
	if strings.Contains(string(data), "userMenu") || strings.Contains(string(data), "login.js") {
		t.Fatalf("index still references login/user menu")
	}
	res, _ = doReq(t, client, "GET", base+"/editor", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("clean url /editor failed: %d", res.StatusCode)
	}
	res, data = doReq(t, client, "GET", base+"/fonts/NotoSansSC-Regular.ttf", nil, nil)
	if res.StatusCode != 200 || len(data) < 5*1024*1024 || data[0] != 0x00 || data[1] != 0x01 {
		t.Fatalf("embedded font route failed: status=%d len=%d", res.StatusCode, len(data))
	}
	res, _ = doReq(t, client, "GET", base+"/login.html", nil, nil)
	if res.StatusCode != 404 {
		t.Fatalf("login page should be removed, got %d", res.StatusCode)
	}
	res, _ = doReq(t, client, "GET", base+"/api/auth/me", nil, nil)
	if res.StatusCode != 404 {
		t.Fatalf("auth api should be removed, got %d", res.StatusCode)
	}
	res, data = doReq(t, client, "GET", base+"/api/health", nil, nil)
	if res.StatusCode != 200 || jsonMap(t, data)["ok"] != true {
		t.Fatalf("health failed")
	}

	// 设置
	res, data = doReq(t, client, "GET", base+"/api/settings", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("settings get failed: %d %s", res.StatusCode, data)
	}
	sm := jsonMap(t, data)
	if sm["printerName"] != "" || sm["defaultPrinter"] != "Test TSC 203" {
		t.Fatalf("unexpected settings: %v", sm)
	}
	if len(sm["printers"].([]any)) != 2 {
		t.Fatalf("expected 2 printers, got %v", sm["printers"])
	}
	res, data = doReq(t, client, "PUT", base+"/api/settings", map[string]any{
		"printerName": "Mock Printer", "density": 12, "speed": 3, "defaultDpi": 300,
		"defaultCopies": 2, "textMode": "bitmap", "sequenceStart": 5,
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("settings put failed: %d %s", res.StatusCode, data)
	}
	sm = jsonMap(t, data)
	if sm["printerName"] != "Mock Printer" || sm["density"].(float64) != 12 || sm["textMode"] != "bitmap" || sm["sequenceStart"].(float64) != 5 {
		t.Fatalf("settings put mismatch: %v", sm)
	}

	// 数据源 CSV 导入
	res, data = doReq(t, client, "POST", base+"/api/datasources/import-csv", map[string]any{
		"name": "客户", "csv": "姓名,编号\n张三,A01\n李四,A02\n",
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("import csv failed: %d %s", res.StatusCode, data)
	}
	ds := jsonMap(t, data)
	dsID := ds["id"]
	if ds["rowCount"].(float64) != 2 || len(ds["columns"].([]any)) != 2 {
		t.Fatalf("imported datasource wrong: %v", ds)
	}
	res, data = doReq(t, client, "GET", base+"/api/datasources", nil, nil)
	if res.StatusCode != 200 || len(jsonArray(t, data)) != 1 {
		t.Fatalf("datasource list failed")
	}

	// 上传图片
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 30), uint8(y * 30), 100, 255})
		}
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	res, data = doReq(t, client, "POST", base+"/api/uploads", pngBuf.Bytes(), map[string]string{
		"Content-Type": "image/png", "X-File-Name": "test.png",
	})
	if res.StatusCode != 201 {
		t.Fatalf("upload failed: %d %s", res.StatusCode, data)
	}
	up := jsonMap(t, data)
	upURL := up["url"].(string)
	res, _ = doReq(t, client, "GET", base+upURL, nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("uploaded file serve failed: %d", res.StatusCode)
	}

	// 模板新建 / 更新（历史版本）
	res, data = doReq(t, client, "POST", base+"/api/templates", map[string]any{
		"name": "测试标签", "category": "测试", "widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203,
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("create template failed: %d %s", res.StatusCode, data)
	}
	tpl := jsonMap(t, data)
	tplID := tpl["id"]
	if tpl["doc"].(map[string]any)["page"].(map[string]any)["dpi"].(float64) != 203 {
		t.Fatalf("template page wrong: %v", tpl)
	}
	docPayload := map[string]any{
		"page": map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
		"objects": []any{
			map[string]any{"id": "t1", "type": "text", "x": 5, "y": 5, "w": 30, "h": 8, "rotation": 0, "content": "{{姓名}}", "fontSize": 4, "fontWeight": "bold", "lineHeight": 1.25, "align": "center", "valign": "top", "wrap": true},
			map[string]any{"id": "b1", "type": "barcode", "x": 5, "y": 15, "w": 40, "h": 12, "rotation": 0, "symbology": "code128", "content": "{{编号}}", "humanReadable": true},
			map[string]any{"id": "q1", "type": "qr", "x": 47, "y": 15, "w": 10, "h": 10, "rotation": 0, "content": "{{编号}}", "ecc": "M"},
			map[string]any{"id": "r1", "type": "rect", "x": 5, "y": 30, "w": 20, "h": 5, "rotation": 0, "strokeWidth": 0.4, "fill": false},
			map[string]any{"id": "l1", "type": "line", "x": 30, "y": 32, "w": 15, "h": 0, "rotation": 0, "strokeWidth": 0.4, "lineStyle": "solid"},
			map[string]any{"id": "i1", "type": "image", "x": 48, "y": 28, "w": 8, "h": 8, "rotation": 0, "src": upURL, "fit": "contain", "threshold": 128, "dither": true, "invert": false},
		},
	}
	res, data = doReq(t, client, "PUT", base+"/api/templates/"+jsonNumToStr(tplID), map[string]any{
		"name": "测试标签", "category": "测试", "doc": docPayload,
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("update template failed: %d %s", res.StatusCode, data)
	}
	if jsonMap(t, data)["objectCount"].(float64) != 6 {
		t.Fatalf("objectCount should be 6")
	}

	// 版本列表与回滚
	res, data = doReq(t, client, "GET", base+"/api/templates/"+jsonNumToStr(tplID)+"/versions", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("versions failed: %d %s", res.StatusCode, data)
	}
	vers := jsonArray(t, data)
	if len(vers) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(vers))
	}
	latest := vers[0].(map[string]any)
	if latest["isCurrent"] != true {
		t.Fatalf("latest version should be current: %v", latest)
	}
	old := vers[1].(map[string]any)
	res, data = doReq(t, client, "POST", base+"/api/templates/"+jsonNumToStr(tplID)+"/versions/"+jsonNumToStr(old["id"])+"/restore", map[string]any{}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("restore failed: %d %s", res.StatusCode, data)
	}
	if jsonMap(t, data)["objectCount"].(float64) != 0 {
		t.Fatalf("restored version should have 0 objects")
	}
	// 恢复包含对象的当前版本（此时 versions[0] 是刚才更新后的版本）
	restoredID := vers[0].(map[string]any)["id"]
	res, data = doReq(t, client, "POST", base+"/api/templates/"+jsonNumToStr(tplID)+"/versions/"+jsonNumToStr(restoredID)+"/restore", map[string]any{}, nil)
	if res.StatusCode != 200 || jsonMap(t, data)["objectCount"].(float64) != 6 {
		t.Fatalf("restore back failed: %d %s", res.StatusCode, data)
	}
	// 仅重命名不产生新版本
	res, data = doReq(t, client, "GET", base+"/api/templates/"+jsonNumToStr(tplID)+"/versions", nil, nil)
	verCountBefore := len(jsonArray(t, data))
	res, _ = doReq(t, client, "PUT", base+"/api/templates/"+jsonNumToStr(tplID), map[string]any{"name": "测试标签2"}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("rename failed")
	}
	res, data = doReq(t, client, "GET", base+"/api/templates/"+jsonNumToStr(tplID)+"/versions", nil, nil)
	if len(jsonArray(t, data)) != verCountBefore {
		t.Fatalf("rename should not create version")
	}

	// 提交打印任务（2 条记录 × 2 份 = 4 张）
	res, data = doReq(t, client, "POST", base+"/api/print", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "copies": 2, "sequenceStart": 5,
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("print submit failed: %d %s", res.StatusCode, data)
	}
	job := jsonMap(t, data)
	jobID := job["id"]
	if job["totalLabels"].(float64) != 4 || job["payloadSummary"] == "" {
		t.Fatalf("job wrong: %v", job)
	}
	select {
	case call := <-calls:
		if call.printer != "Mock Printer" {
			t.Fatalf("print called wrong printer: %q", call.printer)
		}
		s := string(call.data)
		for _, want := range []string{"SIZE 60 mm,40 mm", "DENSITY 12", "SPEED 3", "BARCODE ", "QRCODE ", "BITMAP ", "BOX ", "BAR "} {
			if !strings.Contains(s, want) {
				t.Errorf("printed TSPL missing %q", want)
			}
		}
		if strings.Count(s, "PRINT 1,1") != 4 {
			t.Errorf("expected 4 labels, got %d", strings.Count(s, "PRINT 1,1"))
		}
		// 验证占位符替换
		if strings.Contains(s, "{{") {
			t.Errorf("unresolved placeholders in TSPL")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("queue did not call sender")
	}
	doneJob := waitJobStatus(t, client, base, jobID, "done")
	if doneJob["error"] != nil {
		t.Fatalf("job error not nil: %v", doneJob["error"])
	}
	// 下载载荷
	res, data = doReq(t, client, "GET", base+"/api/print-jobs/"+jsonNumToStr(jobID)+"/payload", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(string(data), "PRINT 1,1") {
		t.Fatalf("payload download failed: %d", res.StatusCode)
	}
	// 任务列表
	res, data = doReq(t, client, "GET", base+"/api/print-jobs?status=done&limit=10", nil, nil)
	if res.StatusCode != 200 || len(jsonArray(t, data)) != 1 {
		t.Fatalf("job list failed: %s", data)
	}
	// 重试（复用载荷）
	res, data = doReq(t, client, "POST", base+"/api/print-jobs/"+jsonNumToStr(jobID)+"/retry", map[string]any{}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("retry failed: %d %s", res.StatusCode, data)
	}
	newJob := jsonMap(t, data)
	if jsonNumToStr(newJob["id"]) == jsonNumToStr(jobID) {
		t.Fatalf("retry should create a new job")
	}
	select {
	case call := <-calls:
		if len(call.data) == 0 {
			t.Fatalf("retry sent empty payload")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("retry queue did not call sender")
	}
	waitJobStatus(t, client, base, newJob["id"], "done")

	// PDF 导出
	res, data = doReq(t, client, "POST", base+"/api/export/pdf", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "copies": 1, "sequenceStart": 5,
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("pdf export failed: %d %s", res.StatusCode, data)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("pdf content-type = %q", ct)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("pdf header invalid: %q", data[:minInt(8, len(data))])
	}

	// 错误情况
	res, data = doReq(t, client, "POST", base+"/api/print", map[string]any{"templateId": 999999}, nil)
	if res.StatusCode != 404 || !strings.Contains(string(data), "模板不存在") {
		t.Fatalf("expected 404 template not found, got %d %s", res.StatusCode, data)
	}
	res, data = doReq(t, client, "POST", base+"/api/print", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "recordRange": "99",
	}, nil)
	if res.StatusCode != 400 || !strings.Contains(string(data), "记录范围") {
		t.Fatalf("expected 400 record range error, got %d %s", res.StatusCode, data)
	}

	// 删除
	res, _ = doReq(t, client, "DELETE", base+"/api/templates/"+jsonNumToStr(tplID), nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("delete template failed")
	}
	res, _ = doReq(t, client, "DELETE", base+"/api/datasources/"+jsonNumToStr(dsID), nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("delete datasource failed")
	}
	res, _ = doReq(t, client, "DELETE", base+"/api/uploads/"+filepath.Base(upURL), nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("delete upload failed")
	}
	res, _ = doReq(t, client, "GET", base+"/api/templates/"+jsonNumToStr(tplID), nil, nil)
	if res.StatusCode != 404 {
		t.Fatalf("deleted template should 404")
	}
}

func TestQueueFailureRecordsError(t *testing.T) {
	srv, ts, _ := setupTestApp(t)
	client := ts.Client()
	base := ts.URL
	srv.queue.sender = func(printerName string, data []byte) error {
		return errors.New("模拟打印机错误")
	}
	res, data := doReq(t, client, "POST", base+"/api/templates", map[string]any{
		"name": "失败测试", "widthMm": 40, "heightMm": 30, "dpi": 203,
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("create template failed")
	}
	tplID := jsonMap(t, data)["id"]
	// 默认 printerName 为空，但 getSystemDefaultPrinter 已被桩为 Test TSC 203
	res, data = doReq(t, client, "POST", base+"/api/print", map[string]any{"templateId": tplID, "copies": 1}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("print submit failed: %d %s", res.StatusCode, data)
	}
	jobID := jsonMap(t, data)["id"]
	job := waitJobStatus(t, client, base, jobID, "failed")
	if !strings.Contains(job["error"].(string), "模拟打印机错误") {
		t.Fatalf("failure error not recorded: %v", job["error"])
	}
}
