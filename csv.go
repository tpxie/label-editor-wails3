package main

import (
	"errors"
	"strings"
)

func detectDelimiter(text string) byte {
	s := strings.TrimPrefix(text, "\uFEFF")
	firstLine := s
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		firstLine = s[:idx]
	}
	counts := map[byte]int{',': 0, ';': 0, '\t': 0}
	inQuote := false
	for i := 0; i < len(firstLine); i++ {
		ch := firstLine[i]
		if ch == '"' {
			if inQuote && i+1 < len(firstLine) && firstLine[i+1] == '"' {
				i++
			} else {
				inQuote = !inQuote
			}
		} else if !inQuote {
			if _, ok := counts[ch]; ok {
				counts[ch]++
			}
		}
	}
	best := byte(',')
	for _, d := range []byte{',', ';', '\t'} {
		if counts[d] > counts[best] {
			best = d
		}
	}
	return best
}

func parseCSVRows(text string, delimiter byte) [][]string {
	s := strings.TrimPrefix(text, "\uFEFF")
	if delimiter == 0 {
		delimiter = detectDelimiter(s)
	}
	rows := [][]string{}
	row := []string{}
	field := []byte{}
	inQuote := false
	i := 0
	for i < len(s) {
		ch := s[i]
		if inQuote {
			if ch == '"' {
				if i+1 < len(s) && s[i+1] == '"' {
					field = append(field, '"')
					i += 2
					continue
				}
				inQuote = false
				i++
				continue
			}
			field = append(field, ch)
			i++
			continue
		}
		if ch == '"' && len(field) == 0 {
			inQuote = true
			i++
			continue
		}
		if ch == delimiter {
			row = append(row, string(field))
			field = field[:0]
			i++
			continue
		}
		if ch == '\r' {
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			row = append(row, string(field))
			field = field[:0]
			rows = append(rows, row)
			row = []string{}
			i++
			continue
		}
		if ch == '\n' {
			row = append(row, string(field))
			field = field[:0]
			rows = append(rows, row)
			row = []string{}
			i++
			continue
		}
		field = append(field, ch)
		i++
	}
	if len(field) > 0 || len(row) > 0 {
		row = append(row, string(field))
		rows = append(rows, row)
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		nonEmpty := false
		for _, c := range r {
			if strings.TrimSpace(c) != "" {
				nonEmpty = true
				break
			}
		}
		if nonEmpty {
			out = append(out, r)
		}
	}
	return out
}

type CSVTable struct {
	Columns []string
	Rows    []map[string]any
}

func csvToTable(text string) (CSVTable, error) {
	grid := parseCSVRows(text, 0)
	if len(grid) == 0 {
		return CSVTable{}, errors.New("CSV 文件为空")
	}
	rawHeader := grid[0]
	used := map[string]bool{}
	columns := make([]string, 0, len(rawHeader))
	for idx, h := range rawHeader {
		name := strings.TrimSpace(truncStr(h, 60))
		if name == "" {
			name = "列" + jsNumberString(float64(idx+1))
		}
		base := name
		n := 2
		for used[name] {
			name = base + "_" + jsNumberString(float64(n))
			n++
		}
		used[name] = true
		columns = append(columns, name)
	}
	if len(grid) < 2 {
		return CSVTable{}, errors.New("CSV 至少需要表头和一行数据")
	}
	if len(columns) > 100 {
		return CSVTable{}, errors.New("CSV 列数过多（最多 100 列）")
	}
	if len(grid)-1 > 5000 {
		return CSVTable{}, errors.New("CSV 行数过多（最多 5000 行）")
	}
	rows := make([]map[string]any, 0, len(grid)-1)
	for r := 1; r < len(grid); r++ {
		row := map[string]any{}
		for ci, col := range columns {
			val := ""
			if ci < len(grid[r]) {
				val = grid[r][ci]
			}
			row[col] = truncStr(val, 2000)
		}
		rows = append(rows, row)
	}
	return CSVTable{Columns: columns, Rows: rows}, nil
}
