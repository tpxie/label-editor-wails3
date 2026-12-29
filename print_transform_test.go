package main

import (
	"database/sql"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestNormalizePrintRotation(t *testing.T) {
	valid := []struct {
		in   any
		want int
	}{
		{nil, 0},
		{"", 0},
		{" ", 0},
		{0, 0},
		{90, 90},
		{180, 180},
		{270, 270},
		{"90", 90},
		{float64(270), 270},
		{360, 0},
		{450, 90},
		{-90, 270},
		{-270, 90},
	}
	for _, tc := range valid {
		got, err := normalizePrintRotation(tc.in)
		if err != nil {
			t.Errorf("normalizePrintRotation(%v) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("normalizePrintRotation(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
	invalid := []any{45, 91, -45, 1.5, "45", "abc", true}
	for _, in := range invalid {
		if _, err := normalizePrintRotation(in); err == nil {
			t.Errorf("normalizePrintRotation(%v) expected error", in)
		} else if !strings.Contains(err.Error(), "整张标签旋转角度必须为 0 / 90 / 180 / 270 之一") {
			t.Errorf("normalizePrintRotation(%v) error = %v", in, err)
		}
	}
}

func near3(a, b float64) bool {
	return math.Abs(a-b) < 0.0011
}

func TestRotateDoc(t *testing.T) {
	baseDoc := Doc{
		Page: map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0},
		Objects: []map[string]any{
			{"id": "t1", "type": "text", "x": 4.0, "y": 5.0, "w": 20.0, "h": 10.0, "rotation": 0.0},
			{"id": "b1", "type": "barcode", "x": 30.0, "y": 20.0, "w": 25.0, "h": 10.0, "rotation": 90.0},
		},
	}
	orig := map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0}

	same, err := rotateDoc(baseDoc, 0)
	if err != nil {
		t.Fatalf("rotate 0 failed: %v", err)
	}
	if same.Page["widthMm"] != 60.0 || same.Objects[0]["x"] != 4.0 {
		t.Fatalf("rotate 0 should return doc unchanged: %+v", same)
	}

	cases := []struct {
		deg     int
		pageW   float64
		pageH   float64
		obj0X   float64
		obj0Y   float64
		obj0Rot float64
		obj1X   float64
		obj1Y   float64
		obj1Rot float64
	}{
		{90, 40, 60, 20, 9, 90, 2.5, 37.5, 180},
		{180, 60, 40, 36, 25, 180, 5, 10, 270},
		{270, 40, 60, 0, 41, 270, 12.5, 12.5, 0},
	}
	for _, tc := range cases {
		got, err := rotateDoc(baseDoc, tc.deg)
		if err != nil {
			t.Fatalf("rotate %d failed: %v", tc.deg, err)
		}
		if !near3(toFloat(got.Page["widthMm"]), tc.pageW) || !near3(toFloat(got.Page["heightMm"]), tc.pageH) {
			t.Fatalf("rotate %d page = %v x %v, want %v x %v", tc.deg, got.Page["widthMm"], got.Page["heightMm"], tc.pageW, tc.pageH)
		}
		if got.Page["gapMm"] != 2.0 || got.Page["dpi"] != 203.0 {
			t.Fatalf("rotate %d should keep page gap/dpi: %+v", tc.deg, got.Page)
		}
		o0, o1 := got.Objects[0], got.Objects[1]
		if !near3(toFloat(o0["x"]), tc.obj0X) || !near3(toFloat(o0["y"]), tc.obj0Y) || !near3(toFloat(o0["rotation"]), tc.obj0Rot) {
			t.Fatalf("rotate %d obj0 = (%v,%v,%v), want (%v,%v,%v)", tc.deg, o0["x"], o0["y"], o0["rotation"], tc.obj0X, tc.obj0Y, tc.obj0Rot)
		}
		if !near3(toFloat(o1["x"]), tc.obj1X) || !near3(toFloat(o1["y"]), tc.obj1Y) || !near3(toFloat(o1["rotation"]), tc.obj1Rot) {
			t.Fatalf("rotate %d obj1 = (%v,%v,%v), want (%v,%v,%v)", tc.deg, o1["x"], o1["y"], o1["rotation"], tc.obj1X, tc.obj1Y, tc.obj1Rot)
		}
		if o0["id"] != "t1" || o1["id"] != "b1" {
			t.Fatalf("rotate %d should keep object fields: %+v %+v", tc.deg, o0, o1)
		}
	}

	// 原文档不能被修改
	for k, v := range orig {
		if baseDoc.Page[k] != v {
			t.Fatalf("original page mutated: %v=%v", k, baseDoc.Page[k])
		}
	}
	if baseDoc.Objects[0]["x"] != 4.0 || baseDoc.Objects[0]["rotation"] != 0.0 {
		t.Fatalf("original object mutated: %+v", baseDoc.Objects[0])
	}

	if _, err := rotateDoc(baseDoc, 45); err == nil {
		t.Fatal("rotate 45 expected error")
	}
}

func TestRotationLabel(t *testing.T) {
	if s := rotationLabel(0); s != "" {
		t.Fatalf("rotationLabel(0) = %q", s)
	}
	for _, deg := range []int{90, 180, 270} {
		want := "整张旋转 " + strconv.Itoa(deg) + "°"
		if got := rotationLabel(deg); got != want {
			t.Fatalf("rotationLabel(%d) = %q, want %q", deg, got, want)
		}
	}
}

func TestTemplateSortOrderMigration(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "old.db")
	raw, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
CREATE TABLE templates (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT '未分类',
  doc_json TEXT NOT NULL,
  width_mm REAL NOT NULL DEFAULT 60,
  height_mm REAL NOT NULL DEFAULT 40,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
INSERT INTO templates (id, name, category, doc_json, width_mm, height_mm, created_at, updated_at) VALUES
  (1, 'a', 'c', '{"page":{"widthMm":60,"heightMm":40},"objects":[]}', 60, 40, '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z'),
  (2, 'b', 'c', '{"page":{"widthMm":60,"heightMm":40},"objects":[]}', 60, 40, '2026-02-01T00:00:00.000Z', '2026-03-01T00:00:00.000Z'),
  (3, 'c', 'c', '{"page":{"widthMm":60,"heightMm":40},"objects":[]}', 60, 40, '2026-03-01T00:00:00.000Z', '2026-02-01T00:00:00.000Z');
`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := openDB(dbPath)
	if err != nil {
		t.Fatalf("openDB old db failed: %v", err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT id, sort_order FROM templates ORDER BY sort_order ASC, id ASC")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type rec struct{ id, order int64 }
	var got []rec
	for rows.Next() {
		var r rec
		if err := rows.Scan(&r.id, &r.order); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	want := []rec{{2, 1}, {3, 2}, {1, 3}}
	if len(got) != len(want) {
		t.Fatalf("migrated rows = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("migrated rows = %+v, want %+v", got, want)
		}
	}
}
