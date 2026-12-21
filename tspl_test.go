package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCSVToTable(t *testing.T) {
	csv := "\uFEFF姓名,备注,姓名\n\"张三\",\"第一行\n第二行\",x\n李四,\"含,逗号\",y\n\n"
	table, err := csvToTable(csv)
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Columns) != 3 || table.Columns[0] != "姓名" || table.Columns[2] != "姓名_2" {
		t.Fatalf("unexpected columns: %v", table.Columns)
	}
	if len(table.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(table.Rows))
	}
	if table.Rows[0]["备注"] != "第一行\n第二行" || table.Rows[1]["备注"] != "含,逗号" {
		t.Fatalf("quoted fields parsed wrong: %#v", table.Rows)
	}
}

func TestCSVSemicolonAndErrors(t *testing.T) {
	table, err := csvToTable("a;b\n1;2\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Columns) != 2 || table.Rows[0]["b"] != "2" {
		t.Fatalf("semicolon parsing failed: %#v", table)
	}
	if _, err := csvToTable("a,b\n"); err == nil {
		t.Fatal("expected error for header without data row")
	}
	if _, err := csvToTable("   \n\n"); err == nil {
		t.Fatal("expected error for empty csv")
	}
}

func TestGenerateTsplMixed(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{DataDir: dir, UploadDir: filepath.Join(dir, "uploads"), JobDir: filepath.Join(dir, "jobs")}
	_ = os.MkdirAll(cfg.UploadDir, 0o755)
	// 生成一张 8x8 的测试 PNG
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
		}
	}
	f, _ := os.Create(filepath.Join(cfg.UploadDir, "test.png"))
	_ = png.Encode(f, img)
	f.Close()

	doc, err := normalizeDocValue(map[string]any{
		"page":    map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
		"objects": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	label := []map[string]any{
		{"id": "t1", "type": "text", "x": 2, "y": 2, "w": 30, "h": 6, "rotation": 0, "content": "Hello", "fontSize": 3, "fontWeight": "normal", "lineHeight": 1.25, "align": "left", "valign": "top", "wrap": true},
		{"id": "t2", "type": "text", "x": 2, "y": 9, "w": 30, "h": 8, "rotation": 0, "content": "中文测试", "fontSize": 3, "fontWeight": "bold", "lineHeight": 1.25, "align": "left", "valign": "top", "wrap": true},
		{"id": "b1", "type": "barcode", "x": 2, "y": 18, "w": 40, "h": 10, "rotation": 0, "symbology": "code128", "content": "ABC-123", "humanReadable": true},
		{"id": "q1", "type": "qr", "x": 44, "y": 2, "w": 14, "h": 14, "rotation": 0, "content": "https://example.com", "ecc": "M"},
		{"id": "r1", "type": "rect", "x": 44, "y": 18, "w": 10, "h": 8, "rotation": 0, "strokeWidth": 0.4, "fill": false},
		{"id": "l1", "type": "line", "x": 2, "y": 30, "w": 20, "h": 0, "rotation": 0, "strokeWidth": 0.4, "lineStyle": "solid"},
		{"id": "l2", "type": "line", "x": 25, "y": 30, "w": 20, "h": 6, "rotation": 0, "strokeWidth": 0.4, "lineStyle": "dashed", "dashLength": 1.5, "gapLength": 1},
		{"id": "i1", "type": "image", "x": 44, "y": 28, "w": 8, "h": 8, "rotation": 0, "src": "/uploads/test.png", "fit": "contain", "threshold": 128, "dither": true, "invert": false},
	}
	settings := Settings{Density: 8, Speed: 4, TextMode: "hybrid"}
	out, err := generateTspl(cfg, &doc, [][]map[string]any{label, label}, settings)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"SIZE 60 mm,40 mm\r\n", "GAP 2 mm,0 mm\r\n", "DIRECTION 1\r\n", "REFERENCE 0,0\r\n", "DENSITY 8\r\n", "SPEED 4\r\n",
		"TEXT ", "BITMAP ", "BARCODE ", "QRCODE ", "BOX ", "BAR ",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("TSPL missing %q", want)
		}
	}
	if strings.Count(s, "PRINT 1,1\r\n") != 2 {
		t.Fatalf("expected 2 PRINT commands, got %d", strings.Count(s, "PRINT 1,1\r\n"))
	}
	if strings.Count(s, "CLS\r\n") != 2 {
		t.Fatalf("expected 2 CLS commands")
	}

	settings.TextMode = "bitmap"
	out2, err := generateTspl(cfg, &doc, [][]map[string]any{label}, settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out2), "\r\nTEXT ") {
		t.Fatalf("bitmap text mode should not emit native TEXT")
	}
}

func TestGenerateTsplBitmapRotationAndBounds(t *testing.T) {
	cfg := &Config{}
	doc, _ := normalizeDocValue(map[string]any{
		"page":    map[string]any{"widthMm": 40, "heightMm": 30, "gapMm": 2, "dpi": 203},
		"objects": []any{},
	})
	label := []map[string]any{
		{"id": "t1", "type": "text", "x": -2, "y": 5, "w": 20, "h": 8, "rotation": 90, "content": "ROTATE", "fontSize": 3, "fontWeight": "normal", "lineHeight": 1.25, "align": "left", "valign": "top", "wrap": true},
	}
	out, err := generateTspl(cfg, &doc, [][]map[string]any{label}, Settings{Density: 8, Speed: 4, TextMode: "hybrid"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "BITMAP ") || strings.Contains(s, "\r\nTEXT ") {
		t.Fatalf("rotated text should be bitmap")
	}
}
