package main

import (
	"strings"
	"testing"
	"time"
)

func TestResolvePlaceholders(t *testing.T) {
	seqStart := 10.0
	now := time.Date(2026, 12, 21, 9, 5, 7, 0, time.Local)
	ctx := PlaceholderContext{
		Data:           map[string]any{"name": "张三"},
		SeqIndex:       2,
		Now:            now,
		SequenceStart:  &seqStart,
		KeepUnresolved: true,
	}
	got := resolvePlaceholders("{{name}}-{{@seq}}-{{@seq:100:2}}-{{@date:yyyy年MM月dd日}}-{{@time:HH:mm:ss}}-{{missing}}", ctx)
	want := "张三-12-104-2026年12月21日-09:05:07-{{missing}}"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	ctx.KeepUnresolved = false
	got = resolvePlaceholders("A{{missing}}B", ctx)
	if got != "AB" {
		t.Fatalf("missing field should be empty when keepUnresolved=false, got %q", got)
	}
}

func TestParseRecordRange(t *testing.T) {
	idx, err := parseRecordRange("1-3,5", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx) != 4 || idx[0] != 0 || idx[1] != 1 || idx[2] != 2 || idx[3] != 4 {
		t.Fatalf("unexpected indices: %v", idx)
	}
	if _, err := parseRecordRange("1-6", 5); err == nil || !strings.Contains(err.Error(), "超出") {
		t.Fatalf("expected out of range error, got %v", err)
	}
	all, err := parseRecordRange(nil, 3)
	if err != nil || len(all) != 3 {
		t.Fatalf("all indices failed: %v %v", all, err)
	}
}

func TestParseCopies(t *testing.T) {
	if parseCopies("3") != 3 || parseCopies(0) != 1 || parseCopies(10000) != 999 || parseCopies("abc") != 1 {
		t.Fatalf("parseCopies unexpected")
	}
}
