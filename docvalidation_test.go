package main

import "testing"

func TestNormalizeDoc(t *testing.T) {
	raw := map[string]any{
		"page": map[string]any{
			"widthMm":  9999,
			"heightMm": 1,
			"gapMm":    100,
			"dpi":      600,
		},
		"objects": []any{
			map[string]any{"id": "a", "type": "text", "x": -5000, "y": 1, "w": 30, "h": 10, "rotation": 135, "fontSize": 1000, "fontWeight": "bold", "align": "bad"},
			map[string]any{"id": "a", "type": "barcode", "symbology": "bad", "content": "123", "humanReadable": "false"},
			map[string]any{"type": "qr", "ecc": "bad", "content": "x"},
			map[string]any{"type": "line", "lineStyle": "dashed", "dashLength": 0.001, "gapLength": 1000},
			map[string]any{"type": "rect", "fill": 1},
			map[string]any{"type": "image", "src": "/uploads/a.png", "fit": "cover", "threshold": 300},
			map[string]any{"type": "image", "src": "http://evil/x.png"},
			map[string]any{"type": "unknown"},
		},
	}
	doc, err := normalizeDocValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Page["widthMm"].(float64) != 500 {
		t.Fatalf("widthMm = %v, want 500", doc.Page["widthMm"])
	}
	if doc.Page["heightMm"].(float64) != 10 {
		t.Fatalf("heightMm = %v, want 10", doc.Page["heightMm"])
	}
	if doc.Page["gapMm"].(float64) != 50 {
		t.Fatalf("gapMm = %v, want 50", doc.Page["gapMm"])
	}
	if len(doc.Objects) != 7 {
		t.Fatalf("objects = %d, want 7", len(doc.Objects))
	}
	text := doc.Objects[0]
	if text["x"].(float64) != -1000 || text["rotation"].(float64) != 180 || text["fontSize"].(float64) != 300 {
		t.Fatalf("text normalization failed: %#v", text)
	}
	if text["align"].(string) != "left" {
		t.Fatalf("align should default to left, got %v", text["align"])
	}
	if doc.Objects[1]["id"].(string) == "a" {
		t.Fatalf("duplicate object id should be regenerated")
	}
	if doc.Objects[1]["symbology"].(string) != "code128" || doc.Objects[1]["humanReadable"].(bool) != false {
		t.Fatalf("barcode normalization failed: %#v", doc.Objects[1])
	}
	if doc.Objects[2]["ecc"].(string) != "M" {
		t.Fatalf("qr ecc default failed")
	}
	if doc.Objects[3]["gapLength"].(float64) != 100 {
		t.Fatalf("line gap clamp failed: %v", doc.Objects[3]["gapLength"])
	}
	if doc.Objects[4]["fill"].(bool) != true {
		t.Fatalf("rect fill failed")
	}
	if doc.Objects[5]["threshold"].(float64) != 255 {
		t.Fatalf("image threshold clamp failed: %v", doc.Objects[5]["threshold"])
	}
	if src, _ := doc.Objects[6]["src"].(string); src != "" {
		t.Fatalf("invalid image src should be cleared, got %q", src)
	}
}
