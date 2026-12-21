package main

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComputeExportMetrics(t *testing.T) {
	page := map[string]any{"widthMm": 60.0, "heightMm": 40.0, "dpi": 203.0}
	m := computeExportMetrics(page, nil)
	if m.DPI != 406 || m.WidthPx != 959 || m.HeightPx != 639 {
		t.Fatalf("scale default metrics wrong: %+v", m)
	}
	m0 := computeExportMetrics(page, 0)
	if m0.WidthPx != 959 || m0.HeightPx != 639 {
		t.Fatalf("scale 0 should fall back to 2, got %+v", m0)
	}
	mBig := computeExportMetrics(page, 10)
	if mBig.DPI != 812 || mBig.WidthPx != 1918 || mBig.HeightPx != 1279 {
		t.Fatalf("scale clamp 4 metrics wrong: %+v", mBig)
	}
	mString := computeExportMetrics(page, "3")
	if mString.DPI != 609 || mString.WidthPx != 1439 || mString.HeightPx != 959 {
		t.Fatalf("string scale metrics wrong: %+v", mString)
	}
	huge := computeExportMetrics(map[string]any{"widthMm": 1000.0, "heightMm": 1000.0, "dpi": 1200.0}, 4)
	if huge.WidthPx != 4096 || huge.HeightPx != 4096 {
		t.Fatalf("max dimension limit failed: %+v", huge)
	}
	// 超长标签：单边不得超过 4096
	long := computeExportMetrics(map[string]any{"widthMm": 1000.0, "heightMm": 50.0, "dpi": 1200.0}, 4)
	if long.WidthPx != 4096 || long.HeightPx != 205 {
		t.Fatalf("long label metrics wrong: %+v", long)
	}
}

func TestGenerateLabelImage(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{DataDir: dir, UploadDir: filepath.Join(dir, "uploads"), JobDir: filepath.Join(dir, "jobs")}
	if err := os.MkdirAll(cfg.UploadDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pngBytes, err := base64.StdEncoding.DecodeString(strings.Split(testPNGBase64(t), ",")[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.UploadDir, "test.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	page := map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0}
	objects := []map[string]any{
		{"id": "border", "type": "rect", "x": 1.0, "y": 1.0, "w": 58.0, "h": 38.0, "rotation": 0.0, "strokeWidth": 0.4, "fill": false},
		{"id": "t1", "type": "text", "x": 4.0, "y": 4.0, "w": 38.0, "h": 8.0, "rotation": 0.0, "content": "产品合格证 A01", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25, "align": "center", "valign": "middle", "wrap": true},
		{"id": "t2", "type": "text", "x": 4.0, "y": 14.0, "w": 30.0, "h": 6.0, "rotation": 90.0, "content": "ROT90", "fontSize": 3.0, "fontWeight": "normal", "lineHeight": 1.25, "align": "left", "valign": "top", "wrap": true},
		{"id": "b1", "type": "barcode", "x": 4.0, "y": 20.0, "w": 38.0, "h": 11.0, "rotation": 0.0, "symbology": "code128", "content": "SN20261201001", "humanReadable": true},
		{"id": "q1", "type": "qr", "x": 46.0, "y": 8.0, "w": 10.0, "h": 10.0, "rotation": 0.0, "content": "SN20261201001", "ecc": "M"},
		{"id": "l1", "type": "line", "x": 4.0, "y": 33.0, "w": 30.0, "h": 0.0, "rotation": 0.0, "strokeWidth": 0.4, "lineStyle": "dashed", "dashLength": 1.5, "gapLength": 1.0},
		{"id": "i1", "type": "image", "x": 46.0, "y": 24.0, "w": 10.0, "h": 10.0, "rotation": 0.0, "src": "/uploads/test.png", "fit": "contain", "threshold": 128.0, "dither": true, "invert": false},
	}
	res, err := generateLabelImage(cfg, page, objects, 2)
	if err != nil {
		t.Fatalf("generate failed: %v", err)
	}
	if res.Width != 959 || res.Height != 639 || res.DPI != 406 {
		t.Fatalf("result metrics wrong: %+v", res)
	}
	img, err := png.Decode(bytes.NewReader(res.Buffer))
	if err != nil {
		t.Fatalf("png decode failed: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 959 || b.Dy() != 639 {
		t.Fatalf("decoded size = %dx%d", b.Dx(), b.Dy())
	}
	// 白底应占多数，且存在黑色像素
	nonWhite := 0
	for y := 0; y < b.Dy(); y += 3 {
		for x := 0; x < b.Dx(); x += 3 {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r < 0x8000 && g < 0x8000 && bl < 0x8000 {
				nonWhite++
			}
		}
	}
	if nonWhite < 500 {
		t.Fatalf("image appears blank, dark sample count=%d", nonWhite)
	}
	r, g, bl, _ := img.At(0, 0).RGBA()
	if r != 0xffff || g != 0xffff || bl != 0xffff {
		t.Fatalf("background should be white, got %d %d %d", r>>8, g>>8, bl>>8)
	}

	// 旋转 + 其他缩放参数可正常运行
	if _, err := generateLabelImage(cfg, page, objects, 1); err != nil {
		t.Fatalf("scale 1 failed: %v", err)
	}
}

func TestGenerateLabelImageErrors(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{DataDir: dir, UploadDir: filepath.Join(dir, "uploads"), JobDir: filepath.Join(dir, "jobs")}
	_ = os.MkdirAll(cfg.UploadDir, 0o755)
	page := map[string]any{"widthMm": 40.0, "heightMm": 30.0, "gapMm": 2.0, "dpi": 203.0}

	_, err := generateLabelImage(cfg, page, []map[string]any{
		{"id": "b", "type": "barcode", "x": 1.0, "y": 1.0, "w": 20.0, "h": 10.0, "content": "", "symbology": "code128"},
	}, 2)
	if err == nil || !strings.Contains(err.Error(), "条码对象处理失败：条码内容为空，无法导出图片") {
		t.Fatalf("unexpected empty barcode error: %v", err)
	}
	_, err = generateLabelImage(cfg, page, []map[string]any{
		{"id": "q", "type": "qr", "x": 1.0, "y": 1.0, "w": 10.0, "h": 10.0, "content": ""},
	}, 2)
	if err == nil || !strings.Contains(err.Error(), "二维码对象处理失败：二维码内容为空，无法导出图片") {
		t.Fatalf("unexpected empty qr error: %v", err)
	}
	_, err = generateLabelImage(cfg, page, []map[string]any{
		{"id": "b", "type": "barcode", "x": 1.0, "y": 1.0, "w": 20.0, "h": 10.0, "content": "123", "symbology": "ean13"},
	}, 2)
	if err == nil || !strings.Contains(err.Error(), "条码对象处理失败：条码内容无效：") {
		t.Fatalf("unexpected invalid barcode error: %v", err)
	}
	_, err = generateLabelImage(cfg, page, []map[string]any{
		{"id": "i", "type": "image", "x": 1.0, "y": 1.0, "w": 10.0, "h": 10.0, "src": "/uploads/not-found.png", "fit": "contain", "threshold": 128.0, "dither": true, "invert": false},
	}, 2)
	if err == nil || !strings.Contains(err.Error(), "图片对象处理失败：图片文件不存在：/uploads/not-found.png") {
		t.Fatalf("unexpected missing image error: %v", err)
	}
}

func TestExportImageAPI(t *testing.T) {
	_, ts, _ := setupTestApp(t)
	client := ts.Client()
	base := ts.URL

	pngBytes, err := base64.StdEncoding.DecodeString(strings.Split(testPNGBase64(t), ",")[1])
	if err != nil {
		t.Fatal(err)
	}
	res, data := doReq(t, client, "POST", base+"/api/uploads", pngBytes, map[string]string{
		"Content-Type": "image/png", "X-File-Name": "logo.png",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", res.StatusCode, data)
	}
	logoURL := jsonMap(t, data)["url"].(string)

	res, data = doReq(t, client, "POST", base+"/api/datasources/import-csv", map[string]any{
		"name": "客户", "csv": "姓名,编号\n张三,SN001\n李四,SN002\n",
	}, nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("import csv failed: %d %s", res.StatusCode, data)
	}
	dsID := jsonMap(t, data)["id"]

	doc := map[string]any{
		"page": map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0},
		"objects": []any{
			map[string]any{"id": "t1", "type": "text", "x": 4.0, "y": 4.0, "w": 40.0, "h": 8.0, "rotation": 0.0, "content": "姓名：{{姓名}}", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25, "align": "left", "valign": "middle", "wrap": true},
			map[string]any{"id": "b1", "type": "barcode", "x": 4.0, "y": 16.0, "w": 40.0, "h": 12.0, "rotation": 0.0, "symbology": "code128", "content": "{{编号}}", "humanReadable": true},
			map[string]any{"id": "q1", "type": "qr", "x": 46.0, "y": 8.0, "w": 10.0, "h": 10.0, "rotation": 0.0, "content": "{{编号}}", "ecc": "M"},
			map[string]any{"id": "r1", "type": "rect", "x": 1.0, "y": 1.0, "w": 58.0, "h": 38.0, "rotation": 0.0, "strokeWidth": 0.4, "fill": false},
			map[string]any{"id": "i1", "type": "image", "x": 46.0, "y": 22.0, "w": 10.0, "h": 10.0, "rotation": 0.0, "src": logoURL, "fit": "contain", "threshold": 128.0, "dither": true, "invert": false},
		},
	}
	res, data = doReq(t, client, "POST", base+"/api/templates", map[string]any{
		"name": "图片/导出:测试", "category": "测试", "widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203,
	}, nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", res.StatusCode, data)
	}
	tplID := jsonMap(t, data)["id"]
	res, data = doReq(t, client, "PUT", base+"/api/templates/"+jsonNumToStr(tplID), map[string]any{"doc": doc}, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("update template failed: %d %s", res.StatusCode, data)
	}

	// 多张标签拒绝
	res, data = doReq(t, client, "POST", base+"/api/export/image", map[string]any{"templateId": tplID, "dataSourceId": dsID, "copies": 1}, nil)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "导出图片仅支持单张标签（当前会生成 2 张）") {
		t.Fatalf("expected single-label rejection, got %d %s", res.StatusCode, data)
	}
	res, data = doReq(t, client, "POST", base+"/api/export/image", map[string]any{"templateId": tplID, "dataSourceId": dsID, "recordRange": "1", "copies": 2}, nil)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "当前会生成 2 张") {
		t.Fatalf("expected copies rejection, got %d %s", res.StatusCode, data)
	}

	// 单张导出成功
	res, data = doReq(t, client, "POST", base+"/api/export/image", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "recordRange": "1", "copies": 1, "sequenceStart": 1, "scale": 2, "keepUnresolved": true,
	}, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("image export failed: %d %s", res.StatusCode, data)
	}
	if res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("content-type = %q", res.Header.Get("Content-Type"))
	}
	if res.Header.Get("X-Image-Width") != "959" || res.Header.Get("X-Image-Height") != "639" || res.Header.Get("X-Image-Dpi") != "406" {
		t.Fatalf("image headers wrong: %v", res.Header)
	}
	cd := res.Header.Get("Content-Disposition")
	if !strings.Contains(cd, `filename="tsc-label-`) || !strings.Contains(cd, "filename*=UTF-8''tsc-") {
		t.Fatalf("content-disposition wrong: %q", cd)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png decode failed: %v", err)
	}
	if img.Bounds().Dx() != 959 || img.Bounds().Dy() != 639 {
		t.Fatalf("png dims = %v", img.Bounds())
	}

	// 1x 导出
	res, data = doReq(t, client, "POST", base+"/api/export/image", map[string]any{
		"templateId": tplID, "dataSourceId": dsID, "recordRange": "1", "copies": 1, "scale": 1,
	}, nil)
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Image-Width") != "480" || res.Header.Get("X-Image-Height") != "320" {
		t.Fatalf("1x image export failed: %d %s %v", res.StatusCode, data, res.Header)
	}
	// 数据绑定错误返回 400 与对象级错误信息
	badDoc := map[string]any{
		"page": map[string]any{"widthMm": 40.0, "heightMm": 30.0, "gapMm": 2.0, "dpi": 203.0},
		"objects": []any{
			map[string]any{"id": "b1", "type": "barcode", "x": 2.0, "y": 2.0, "w": 20.0, "h": 10.0, "rotation": 0.0, "symbology": "code128", "content": "", "humanReadable": true},
		},
	}
	res, data = doReq(t, client, "POST", base+"/api/templates", map[string]any{"name": "空条码", "doc": badDoc}, nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create bad template failed: %d %s", res.StatusCode, data)
	}
	badID := jsonMap(t, data)["id"]
	res, data = doReq(t, client, "POST", base+"/api/export/image", map[string]any{"templateId": badID, "copies": 1}, nil)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "条码对象处理失败：条码内容为空，无法导出图片") {
		t.Fatalf("unexpected bad image export response: %d %s", res.StatusCode, data)
	}
}
