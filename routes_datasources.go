package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

type dataSourceRow struct {
	ID          int64
	Name        string
	Type        string
	ColumnsJSON string
	RowsJSON    string
	UpdatedAt   string
}

func scanDataSourceRow(s rowScanner) (*dataSourceRow, error) {
	var r dataSourceRow
	if err := s.Scan(&r.ID, &r.Name, &r.Type, &r.ColumnsJSON, &r.RowsJSON, &r.UpdatedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func normalizeColumns(input any) []string {
	var raw []any
	switch v := input.(type) {
	case []any:
		raw = v
	case []string:
		raw = make([]any, len(v))
		for i, s := range v {
			raw[i] = s
		}
	default:
		return []string{}
	}
	used := map[string]bool{}
	cols := []string{}
	for _, r := range raw {
		name := truncStr(strings.TrimSpace(strOf(r)), 60)
		if name == "" {
			continue
		}
		base := name
		n := 2
		for used[name] {
			name = base + "_" + jsNumberString(float64(n))
			n++
		}
		used[name] = true
		cols = append(cols, name)
		if len(cols) >= 100 {
			break
		}
	}
	return cols
}

func normalizeRows(input any, columns []string) []map[string]any {
	out := []map[string]any{}
	var raw []any
	switch v := input.(type) {
	case []any:
		raw = v
	case []map[string]any:
		raw = make([]any, len(v))
		for i, m := range v {
			raw[i] = m
		}
	default:
		return out
	}
	if len(raw) > 5000 {
		raw = raw[:5000]
	}
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			continue
		}
		row := map[string]any{}
		for _, col := range columns {
			v := m[col]
			if v == nil {
				row[col] = ""
			} else {
				row[col] = truncStr(strOf(v), 2000)
			}
		}
		out = append(out, row)
	}
	return out
}

func parseDataSourceRow(row *dataSourceRow) ([]string, []map[string]any) {
	var columns []string
	var rows []map[string]any
	_ = json.Unmarshal([]byte(row.ColumnsJSON), &columns)
	_ = json.Unmarshal([]byte(row.RowsJSON), &rows)
	if columns == nil {
		columns = []string{}
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	return columns, rows
}

func dataSourceFull(row *dataSourceRow) map[string]any {
	columns, rows := parseDataSourceRow(row)
	return map[string]any{
		"id":        row.ID,
		"name":      row.Name,
		"type":      row.Type,
		"columns":   columns,
		"rows":      rows,
		"rowCount":  len(rows),
		"updatedAt": row.UpdatedAt,
	}
}

func dataSourceSummary(row *dataSourceRow) map[string]any {
	columns, rows := parseDataSourceRow(row)
	return map[string]any{
		"id":        row.ID,
		"name":      row.Name,
		"type":      row.Type,
		"columns":   columns,
		"rowCount":  len(rows),
		"updatedAt": row.UpdatedAt,
	}
}

func (s *Server) getDataSourceRow(id int64) (*dataSourceRow, error) {
	row, err := scanDataSourceRow(s.db.QueryRow("SELECT id, name, type, columns_json, rows_json, updated_at FROM data_sources WHERE id = ?", id))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, httpErr(http.StatusNotFound, "数据源不存在")
		}
		return nil, err
	}
	return row, nil
}

func (s *Server) handleDataSourcesList(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query("SELECT id, name, type, columns_json, rows_json, updated_at FROM data_sources ORDER BY updated_at DESC, id DESC")
	if err != nil {
		writeError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		row, err := scanDataSourceRow(rows)
		if err != nil {
			continue
		}
		out = append(out, dataSourceSummary(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDataSourceCreate(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	name := truncStr(strings.TrimSpace(strOf(body["name"])), 100)
	if name == "" {
		name = "未命名数据源"
	}
	typ := "manual"
	if strOf(body["type"]) == "csv" {
		typ = "csv"
	}
	columns := normalizeColumns(body["columns"])
	if len(columns) == 0 {
		columns = []string{"字段1", "字段2"}
	}
	rowsInput := body["rows"]
	var rows []map[string]any
	if arr, ok := rowsInput.([]any); ok && len(arr) > 0 {
		rows = normalizeRows(rowsInput, columns)
	} else {
		empty := map[string]any{}
		for _, c := range columns {
			empty[c] = ""
		}
		rows = normalizeRows([]any{empty}, columns)
	}
	colsJSON, _ := json.Marshal(columns)
	rowsJSON, _ := json.Marshal(rows)
	now := nowISO()
	res, err := s.db.Exec("INSERT INTO data_sources (name, type, columns_json, rows_json, updated_at) VALUES (?, ?, ?, ?, ?)",
		name, typ, string(colsJSON), string(rowsJSON), now)
	if err != nil {
		writeError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	row, err := s.getDataSourceRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, dataSourceFull(row))
}

func (s *Server) handleDataSourceImportCSV(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	csv := strOf(body["csv"])
	if strings.TrimSpace(csv) == "" {
		writeError(w, httpErr(http.StatusBadRequest, "CSV 内容为空"))
		return
	}
	if len(csv) > 5*1024*1024 {
		writeError(w, httpErr(http.StatusBadRequest, "CSV 文件过大（最大 5MB）"))
		return
	}
	table, err := csvToTable(csv)
	if err != nil {
		writeError(w, httpErr(http.StatusBadRequest, err.Error()))
		return
	}
	name := truncStr(strings.TrimSpace(strOf(body["name"])), 100)
	if name == "" {
		name = "CSV 数据源"
	}
	colsJSON, _ := json.Marshal(table.Columns)
	rowsJSON, _ := json.Marshal(table.Rows)
	now := nowISO()
	res, err := s.db.Exec("INSERT INTO data_sources (name, type, columns_json, rows_json, updated_at) VALUES (?, ?, ?, ?, ?)",
		name, "csv", string(colsJSON), string(rowsJSON), now)
	if err != nil {
		writeError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	row, err := s.getDataSourceRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, dataSourceFull(row))
}

func (s *Server) handleDataSourceGet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getDataSourceRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dataSourceFull(row))
}

func (s *Server) handleDataSourceUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getDataSourceRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	oldColumns, oldRows := parseDataSourceRow(row)
	name := row.Name
	if v, ok := body["name"]; ok {
		name = truncStr(strings.TrimSpace(strOf(v)), 100)
		if name == "" {
			name = "未命名数据源"
		}
	}
	columns := oldColumns
	if v, ok := body["columns"]; ok {
		columns = normalizeColumns(v)
	}
	rows := normalizeRows(oldRows, columns)
	if v, ok := body["rows"]; ok {
		rows = normalizeRows(v, columns)
	}
	typ := row.Type
	if v, ok := body["type"]; ok {
		if strOf(v) == "csv" {
			typ = "csv"
		} else {
			typ = "manual"
		}
	}
	if len(columns) == 0 {
		writeError(w, httpErr(http.StatusBadRequest, "至少需要一个字段列"))
		return
	}
	colsJSON, _ := json.Marshal(columns)
	rowsJSON, _ := json.Marshal(rows)
	now := nowISO()
	if _, err := s.db.Exec("UPDATE data_sources SET name = ?, type = ?, columns_json = ?, rows_json = ?, updated_at = ? WHERE id = ?",
		name, typ, string(colsJSON), string(rowsJSON), now, row.ID); err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.getDataSourceRow(row.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dataSourceFull(updated))
}

func (s *Server) handleDataSourceDelete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getDataSourceRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.db.Exec("DELETE FROM data_sources WHERE id = ?", row.ID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
