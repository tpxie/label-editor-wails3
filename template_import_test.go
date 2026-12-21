package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func testPNGBase64(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 60), uint8(y * 60), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func validImportPayload() map[string]any {
	return map[string]any{
		"format":     "tsc-label-template",
		"version":    float64(1),
		"exportedAt": "2026-12-21T08:00:00.000Z",
		"name":       " 导入模板 ",
		"category":   " 测试分类 ",
		"doc": map[string]any{
			"page": map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0},
			"objects": []any{
				map[string]any{
					"id": "t1", "type": "text", "x": 5.0, "y": 5.0, "w": 30.0, "h": 10.0, "rotation": 0.0,
					"content": "{{姓名}}", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25,
					"align": "center", "valign": "middle", "wrap": true,
				},
				map[string]any{
					"id": "i1", "type": "image", "x": 5.0, "y": 20.0, "w": 12.0, "h": 12.0, "rotation": 90.0,
					"src": "/uploads/a.png", "fit": "cover", "threshold": 128.0, "dither": true, "invert": false,
				},
			},
		},
		"images": map[string]any{
			"/uploads/a.png": map[string]any{"mime": "image/png", "data": "data:image/png;base64,AAAA"},
		},
	}
}

func TestParseTemplateImportValid(t *testing.T) {
	parsed, err := parseTemplateImport(validImportPayload())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if parsed.Name != "导入模板" || parsed.Category != "测试分类" {
		t.Fatalf("name/category wrong: %q %q", parsed.Name, parsed.Category)
	}
	if len(parsed.Doc.Objects) != 2 {
		t.Fatalf("objects count = %d", len(parsed.Doc.Objects))
	}
	if parsed.Doc.Objects[1]["src"] != "/uploads/a.png" || parsed.Doc.Objects[1]["rotation"] != 90.0 {
		t.Fatalf("image object parsed wrong: %#v", parsed.Doc.Objects[1])
	}
	if parsed.Images["/uploads/a.png"].Base64 != "AAAA" {
		t.Fatalf("image base64 not parsed")
	}
	// 默认值填充
	delete(parsed.Doc.Page, "unused")
	minimal := map[string]any{
		"format": "tsc-label-template", "version": float64(1), "name": "最小模板",
		"doc": map[string]any{
			"page": map[string]any{"widthMm": 50.0, "heightMm": 30.0},
			"objects": []any{
				map[string]any{"id": "o1", "type": "qr", "x": 1.0, "y": 2.0, "w": 10.0, "h": 10.0, "content": "abc"},
			},
		},
	}
	p2, err := parseTemplateImport(minimal)
	if err != nil {
		t.Fatalf("minimal import failed: %v", err)
	}
	if p2.Category != "未分类" || p2.Doc.Page["dpi"].(float64) != 203 || p2.Doc.Objects[0]["ecc"] != "M" {
		t.Fatalf("defaults not applied: %#v", p2)
	}
}

func cloneJSONMap(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTemplateJSONImportAPI(t *testing.T) {
	_, ts, _ := setupTestApp(t)
	client := ts.Client()
	base := ts.URL

	// 上传原始图片
	dataURL := testPNGBase64(t)
	pngBytes, err := base64.StdEncoding.DecodeString(strings.Split(dataURL, ",")[1])
	if err != nil {
		t.Fatal(err)
	}
	res, data := doReq(t, client, "POST", base+"/api/uploads", pngBytes, map[string]string{
		"Content-Type": "image/png", "X-File-Name": "photo.png",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", res.StatusCode, data)
	}
	origURL := jsonMap(t, data)["url"].(string)

	// 创建含图片的模板作为导出源
	res, data = doReq(t, client, "POST", base+"/api/templates", map[string]any{
		"name": "导出源模板", "category": "源分类", "widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203,
	}, nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", res.StatusCode, data)
	}
	tplID := jsonMap(t, data)["id"]
	srcDoc := map[string]any{
		"page": map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0},
		"objects": []any{
			map[string]any{"id": "t1", "type": "text", "x": 5.0, "y": 5.0, "w": 30.0, "h": 8.0, "rotation": 0.0, "content": "{{姓名}}", "fontSize": 4.0, "fontWeight": "bold", "lineHeight": 1.25, "align": "center", "valign": "top", "wrap": true},
			map[string]any{"id": "i1", "type": "image", "x": 5.0, "y": 18.0, "w": 12.0, "h": 12.0, "rotation": 0.0, "src": origURL, "fit": "contain", "threshold": 128.0, "dither": true, "invert": false},
		},
	}
	res, data = doReq(t, client, "PUT", base+"/api/templates/"+jsonNumToStr(tplID), map[string]any{
		"name": "导出源模板", "category": "源分类", "doc": srcDoc,
	}, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("update source template failed: %d %s", res.StatusCode, data)
	}

	buildPayload := func() map[string]any {
		return map[string]any{
			"format":     "tsc-label-template",
			"version":    1,
			"exportedAt": "2026-12-21T08:00:00.000Z",
			"name":       "导入模板",
			"category":   "导入分类",
			"doc":        cloneJSONMap(t, srcDoc),
			"images": map[string]any{
				origURL: map[string]any{"mime": "image/png", "data": dataURL},
			},
		}
	}

	// 正常导入：图片重新落盘并改写 src
	res, data = doReq(t, client, "POST", base+"/api/templates/import", buildPayload(), nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("import failed: %d %s", res.StatusCode, data)
	}
	imported := jsonMap(t, data)
	if imported["name"] != "导入模板" || imported["category"] != "导入分类" {
		t.Fatalf("imported meta wrong: %v", imported)
	}
	if imported["versionCount"].(float64) != 1 || imported["objectCount"].(float64) != 2 {
		t.Fatalf("imported counts wrong: %v", imported)
	}
	importedDoc := imported["doc"].(map[string]any)
	objs := importedDoc["objects"].([]any)
	newURL := objs[1].(map[string]any)["src"].(string)
	if !strings.HasPrefix(newURL, "/uploads/") || newURL == origURL {
		t.Fatalf("imported image src should be rewritten to a new upload, got %q (orig %q)", newURL, origURL)
	}
	res, data = doReq(t, client, "GET", base+newURL, nil, nil)
	if res.StatusCode != http.StatusOK || !bytes.Equal(data, pngBytes) {
		t.Fatalf("rewritten image not readable or content mismatch: %d len=%d", res.StatusCode, len(data))
	}
	res, data = doReq(t, client, "GET", base+"/api/uploads", nil, nil)
	uploadCount := len(jsonArray(t, data))
	if uploadCount != 2 {
		t.Fatalf("expected 2 uploads after import, got %d", uploadCount)
	}

	// 返回首页会调用模板列表（含版本数量）与分类列表，验证不会卡加载
	res, data = doReq(t, client, "GET", base+"/api/templates", nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("template list after import failed: %d %s", res.StatusCode, data)
	}
	if items := jsonArray(t, data); len(items) != 2 {
		t.Fatalf("template list expected 2 items (source + imported), got %d", len(items))
	}
	res, data = doReq(t, client, "GET", base+"/api/templates/categories", nil, nil)
	if res.StatusCode != http.StatusOK || len(jsonArray(t, data)) == 0 {
		t.Fatalf("template categories failed: %d %s", res.StatusCode, data)
	}

	// 校验失败：format / version / 字段
	bad := buildPayload()
	bad["format"] = "wrong"
	bad["version"] = 2
	res, data = doReq(t, client, "POST", base+"/api/templates/import", bad, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected validation error, got %d %s", res.StatusCode, data)
	}
	badMsg := jsonMap(t, data)["error"].(string)
	if !strings.Contains(badMsg, "JSON 校验失败：") || !strings.Contains(badMsg, `format：必须为 "tsc-label-template"`) || !strings.Contains(badMsg, "version：仅支持版本 1，当前为 2") {
		t.Fatalf("unexpected validation error: %s", badMsg)
	}

	// 引用未内嵌且服务器不存在的图片
	missing := buildPayload()
	delete(missing, "images")
	objs = missing["doc"].(map[string]any)["objects"].([]any)
	objs[1].(map[string]any)["src"] = "/uploads/not-exist.png"
	res, data = doReq(t, client, "POST", base+"/api/templates/import", missing, nil)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "在当前服务器不存在") {
		t.Fatalf("expected missing image error, got %d %s", res.StatusCode, data)
	}

	// 引用未内嵌但服务器已存在的图片：允许导入并保留原路径
	existing := buildPayload()
	delete(existing, "images")
	res, data = doReq(t, client, "POST", base+"/api/templates/import", existing, nil)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("import with existing image failed: %d %s", res.StatusCode, data)
	}
	existingObj := jsonMap(t, data)["doc"].(map[string]any)["objects"].([]any)
	if existingObj[1].(map[string]any)["src"].(string) != origURL {
		t.Fatalf("existing image src should stay %q, got %v", origURL, existingObj[1].(map[string]any)["src"])
	}

	// 内嵌图片数据无法解码：返回 400 且不残留上传文件
	badImg := buildPayload()
	badImg["images"] = map[string]any{
		origURL: map[string]any{"mime": "image/png", "data": "data:image/png;base64,aGVsbG8="},
	}
	res, data = doReq(t, client, "POST", base+"/api/templates/import", badImg, nil)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "内嵌图片无法解码") {
		t.Fatalf("expected decode error, got %d %s", res.StatusCode, data)
	}

	// 第一张图片有效、第二张缺失：失败后清理已写入的新图片
	partial := buildPayload()
	partialDoc := partial["doc"].(map[string]any)
	objs = partialDoc["objects"].([]any)
	objs = append(objs, map[string]any{"id": "i2", "type": "image", "x": 20.0, "y": 18.0, "w": 10.0, "h": 10.0, "rotation": 0.0, "src": "/uploads/missing2.png", "fit": "contain", "threshold": 128.0, "dither": true, "invert": false})
	partialDoc["objects"] = objs
	res, data = doReq(t, client, "POST", base+"/api/templates/import", partial, nil)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(data), "missing2.png") {
		t.Fatalf("expected partial import error, got %d %s", res.StatusCode, data)
	}
	res, data = doReq(t, client, "GET", base+"/api/uploads", nil, nil)
	if len(jsonArray(t, data)) != uploadCount {
		t.Fatalf("saved images should be cleaned up after failed import")
	}
}

func TestParseTemplateImportValidationErrors(t *testing.T) {
	t.Run("format/version/name", func(t *testing.T) {
		p := validImportPayload()
		p["format"] = "other"
		p["version"] = float64(2)
		p["name"] = ""
		_, err := parseTemplateImport(p)
		if err == nil {
			t.Fatal("expected validation error")
		}
		msg := err.Error()
		for _, want := range []string{
			`format：必须为 "tsc-label-template"`,
			"version：仅支持版本 1，当前为 2",
			"name：标签名称不能为空",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("error missing %q:\n%s", want, msg)
			}
		}
	})
	t.Run("version missing shows undefined", func(t *testing.T) {
		p := validImportPayload()
		delete(p, "version")
		_, err := parseTemplateImport(p)
		if err == nil || !strings.Contains(err.Error(), "当前为 undefined") {
			t.Fatalf("unexpected: %v", err)
		}
	})
	t.Run("object fields", func(t *testing.T) {
		p := validImportPayload()
		doc := p["doc"].(map[string]any)
		doc["objects"] = []any{
			map[string]any{"id": "x", "type": "unknown", "x": 0.0, "y": 0.0, "w": 1.0, "h": 1.0},
			map[string]any{"id": "dup", "type": "qr", "x": 5000.0, "y": 0.0, "w": 10.0, "h": 10.0, "rotation": 45.0, "content": "a", "ecc": "Z"},
			map[string]any{"id": "dup", "type": "text", "x": 0.0, "y": 0.0, "w": 10.0, "h": 10.0},
			map[string]any{"id": "bad id!", "type": "rect", "x": 0.0, "y": 0.0, "w": 10.0, "h": 10.0, "fill": "yes"},
		}
		_, err := parseTemplateImport(p)
		if err == nil {
			t.Fatal("expected validation error")
		}
		msg := err.Error()
		for _, want := range []string{
			"doc.objects[0].type：必须为 text / barcode / qr / line / rect / image 之一",
			"doc.objects[1].x：必须在 -1000–1000 之间，当前为 5000",
			"doc.objects[1].rotation：必须为 0 / 90 / 180 / 270 之一",
			"doc.objects[1].ecc：必须为以下值之一：L / M / Q / H",
			"doc.objects[2].id：与前面的对象重复：dup",
			"doc.objects[2].content：缺少必填字段",
			"doc.objects[3].id：必须为 1–64 位字母",
			"doc.objects[3].fill：必须为布尔值 true / false",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("error missing %q:\n%s", want, msg)
			}
		}
	})
	t.Run("image errors", func(t *testing.T) {
		p := validImportPayload()
		p["images"] = map[string]any{
			"/uploads/a.png":     map[string]any{"mime": "image/jpeg", "data": "data:image/png;base64,AAAA"},
			"/uploads/bad.png":   map[string]any{"mime": "image/svg+xml", "data": "data:image/png;base64,AAAA"},
			"http://evil/x.png":  map[string]any{"mime": "image/png", "data": "data:image/png;base64,AAAA"},
			"/uploads/short.png": map[string]any{"mime": "image/png", "data": "data:image/png;base64,AAA"},
		}
		_, err := parseTemplateImport(p)
		if err == nil {
			t.Fatal("expected validation error")
		}
		msg := err.Error()
		for _, want := range []string{
			`images["/uploads/a.png"].mime：与 data URL 中的图片类型（image/png）不一致`,
			`images["/uploads/bad.png"].mime：必须为 png / jpeg / gif / bmp / webp`,
			`images["http://evil/x.png"]：键必须为 /uploads/ 下的图片路径`,
			`images["/uploads/short.png"].data：base64 长度无效`,
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("error missing %q:\n%s", want, msg)
			}
		}
	})
}
