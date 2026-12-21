package main

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DataSourceData struct {
	ID      int64
	Name    string
	Columns []string
	Rows    []map[string]any
}

func parseRecordRange(rangeVal any, total int) ([]int, error) {
	if total <= 0 {
		return nil, errors.New("没有可打印的记录")
	}
	if rangeVal == nil {
		return allIndices(total), nil
	}
	if s, ok := rangeVal.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" || s == "all" {
			return allIndices(total), nil
		}
	}
	var parts []string
	switch v := rangeVal.(type) {
	case []any:
		for _, item := range v {
			parts = append(parts, strOf(item))
		}
	case []string:
		parts = append(parts, v...)
	case string:
		for _, p := range recordRangeSplitRe.Split(v, -1) {
			if p != "" {
				parts = append(parts, p)
			}
		}
	default:
		parts = []string{strOf(v)}
	}
	if len(parts) == 0 {
		return allIndices(total), nil
	}
	out := []int{}
	seen := map[int]bool{}
	add := func(idx int) error {
		i := idx - 1
		if i < 0 || i >= total {
			return fmt.Errorf("记录范围超出数据源记录数（共 %d 条）：%d", total, idx)
		}
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
		return nil
	}
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		if m := recordRangeRe.FindStringSubmatch(part); m != nil {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			if a > b {
				a, b = b, a
			}
			if b-a > 5000 {
				return nil, errors.New("记录范围过大")
			}
			for i := a; i <= b; i++ {
				if err := add(i); err != nil {
					return nil, err
				}
			}
		} else if digitsOnlyRe.MatchString(part) {
			n, _ := strconv.Atoi(part)
			if err := add(n); err != nil {
				return nil, err
			}
		} else {
			return nil, errors.New("记录范围格式无效，示例：1-10 或 1,3,5")
		}
	}
	return out, nil
}

var recordRangeSplitRe = regexp.MustCompile(`[,，;；\s]+`)
var recordRangeRe = regexp.MustCompile(`^(\d+)\s*[-~]\s*(\d+)$`)
var digitsOnlyRe = regexp.MustCompile(`^\d+$`)

func allIndices(total int) []int {
	out := make([]int, total)
	for i := range out {
		out[i] = i
	}
	return out
}

func parseCopies(value any) int {
	f, ok := numericValue(value)
	if !ok {
		return 1
	}
	n := math.Round(f)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 1
	}
	if n < 1 {
		return 1
	}
	if n > 999 {
		return 999
	}
	return int(n)
}

func normalizeDataSourceRow(row map[string]any, columns []string) map[string]any {
	out := make(map[string]any, len(columns))
	for _, col := range columns {
		if row != nil {
			if v, ok := row[col]; ok && v != nil {
				out[col] = strOf(v)
			} else {
				out[col] = ""
			}
		} else {
			out[col] = ""
		}
	}
	return out
}

type ResolveObjectsContext struct {
	Data           map[string]any
	SeqIndex       int
	Now            time.Time
	SequenceStart  float64
	KeepUnresolved bool
}

func resolveObjects(objects []map[string]any, ctx ResolveObjectsContext) []map[string]any {
	out := make([]map[string]any, 0, len(objects))
	seq := ctx.SequenceStart
	for _, obj := range objects {
		clone := make(map[string]any, len(obj))
		for k, v := range obj {
			clone[k] = v
		}
		typ := strOf(clone["type"])
		if typ == "text" || typ == "barcode" || typ == "qr" {
			content := ""
			if clone["content"] != nil {
				content = strOf(clone["content"])
			}
			clone["content"] = resolvePlaceholders(content, PlaceholderContext{
				Data:           ctx.Data,
				SeqIndex:       ctx.SeqIndex,
				Now:            ctx.Now,
				SequenceStart:  &seq,
				KeepUnresolved: ctx.KeepUnresolved,
			})
		}
		out = append(out, clone)
	}
	return out
}

type BuiltLabels struct {
	Labels        [][]map[string]any
	TotalLabels   int
	RecordCount   int
	Copies        int
	TotalRecords  int
	RecordIndices []int
}

func buildLabels(doc *Doc, dataSource *DataSourceData, recordRange any, copies int, sequenceStart int, now time.Time, keepUnresolved bool) (BuiltLabels, error) {
	if copies < 1 {
		copies = 1
	}
	var rows []map[string]any
	if dataSource != nil {
		rows = dataSource.Rows
	}
	totalRecords := len(rows)
	var recordIndices []int
	var err error
	if dataSource == nil {
		recordIndices, err = parseRecordRange(recordRange, 1)
	} else {
		if totalRecords == 0 {
			return BuiltLabels{}, fmt.Errorf("数据源「%s」没有任何记录", dataSource.Name)
		}
		recordIndices, err = parseRecordRange(recordRange, totalRecords)
	}
	if err != nil {
		return BuiltLabels{}, err
	}
	var columns []string
	if dataSource != nil {
		columns = dataSource.Columns
	}
	labels := make([][]map[string]any, 0, len(recordIndices)*copies)
	for _, ri := range recordIndices {
		var record map[string]any
		if dataSource != nil {
			record = normalizeDataSourceRow(rows[ri], columns)
		} else {
			record = map[string]any{}
		}
		for c := 0; c < copies; c++ {
			seqIndex := len(labels)
			labels = append(labels, resolveObjects(doc.Objects, ResolveObjectsContext{
				Data:           record,
				SeqIndex:       seqIndex,
				Now:            now,
				SequenceStart:  float64(sequenceStart),
				KeepUnresolved: keepUnresolved,
			}))
		}
	}
	return BuiltLabels{
		Labels:        labels,
		TotalLabels:   len(labels),
		RecordCount:   len(recordIndices),
		Copies:        copies,
		TotalRecords:  totalRecords,
		RecordIndices: recordIndices,
	}, nil
}

func kbString(bytes int) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.2f MB", float64(bytes)/1024/1024)
}

type PayloadResult struct {
	Buffer      []byte
	Summary     string
	TotalLabels int
	RecordCount int
	Copies      int
}

func generatePrintPayload(cfg *Config, doc *Doc, dataSource *DataSourceData, recordRange any, copies int, sequenceStart int, settings Settings) (PayloadResult, error) {
	built, err := buildLabels(doc, dataSource, recordRange, copies, sequenceStart, time.Now(), false)
	if err != nil {
		return PayloadResult{}, err
	}
	buf, err := generateTspl(cfg, doc, built.Labels, settings)
	if err != nil {
		return PayloadResult{}, err
	}
	summary := fmt.Sprintf("%d 条记录 × %d 份 = %d 张 · %s", built.RecordCount, built.Copies, built.TotalLabels, kbString(len(buf)))
	return PayloadResult{Buffer: buf, Summary: summary, TotalLabels: built.TotalLabels, RecordCount: built.RecordCount, Copies: built.Copies}, nil
}
