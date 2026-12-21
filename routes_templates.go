package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

type templateRow struct {
	ID        int64
	Name      string
	Category  string
	DocJSON   string
	WidthMM   float64
	HeightMM  float64
	CreatedAt string
	UpdatedAt string
}

func scanTemplateRow(s rowScanner) (*templateRow, error) {
	var r templateRow
	err := s.Scan(&r.ID, &r.Name, &r.Category, &r.DocJSON, &r.WidthMM, &r.HeightMM, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func parseDocJSON(docJSON string) Doc {
	var raw any
	if err := json.Unmarshal([]byte(docJSON), &raw); err != nil {
		return defaultDoc()
	}
	doc, err := normalizeDocValue(raw)
	if err != nil {
		return defaultDoc()
	}
	return doc
}

func defaultDoc() Doc {
	doc, err := normalizeDocValue(map[string]any{
		"page":    map[string]any{"widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203},
		"objects": []any{},
	})
	if err != nil {
		return Doc{Page: map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0}, Objects: []map[string]any{}}
	}
	return doc
}

func (s *Server) versionCount(templateID int64) int {
	var c int
	_ = s.db.QueryRow("SELECT COUNT(*) FROM template_versions WHERE template_id = ?", templateID).Scan(&c)
	return c
}

func (s *Server) templateSummary(row *templateRow) map[string]any {
	var raw struct {
		Page    map[string]any `json:"page"`
		Objects []any          `json:"objects"`
	}
	_ = json.Unmarshal([]byte(row.DocJSON), &raw)
	gap := 0.0
	if raw.Page != nil {
		if v, ok := raw.Page["gapMm"]; ok && v != nil {
			gap = toFloat(v)
		}
	}
	dpi := 203
	if raw.Page != nil {
		if v, ok := raw.Page["dpi"]; ok && v != nil && toFloat(v) > 0 {
			dpi = int(toFloat(v))
		}
	}
	return map[string]any{
		"id":           row.ID,
		"name":         row.Name,
		"category":     row.Category,
		"widthMm":      row.WidthMM,
		"heightMm":     row.HeightMM,
		"gapMm":        gap,
		"dpi":          dpi,
		"objectCount":  len(raw.Objects),
		"versionCount": s.versionCount(row.ID),
		"createdAt":    row.CreatedAt,
		"updatedAt":    row.UpdatedAt,
	}
}

func (s *Server) templateFull(row *templateRow) map[string]any {
	out := s.templateSummary(row)
	out["doc"] = parseDocJSON(row.DocJSON)
	return out
}

func (s *Server) getTemplateRow(id int64) (*templateRow, error) {
	row, err := scanTemplateRow(s.db.QueryRow("SELECT id, name, category, doc_json, width_mm, height_mm, created_at, updated_at FROM templates WHERE id = ?", id))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, httpErr(http.StatusNotFound, "模板不存在")
		}
		return nil, err
	}
	return row, nil
}

func (s *Server) insertTemplateVersion(templateID int64, doc Doc) error {
	docJSON, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT INTO template_versions (template_id, doc_json, saved_at) VALUES (?, ?, ?)", templateID, string(docJSON), nowISO())
	return err
}

func (s *Server) handleTemplateCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query("SELECT DISTINCT category FROM templates ORDER BY category")
	if err != nil {
		writeError(w, err)
		return
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err == nil && c != "" {
			out = append(out, c)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTemplatesList(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	sqlStr := "SELECT id, name, category, doc_json, width_mm, height_mm, created_at, updated_at FROM templates"
	var where []string
	var args []any
	if q != "" {
		where = append(where, "(name LIKE ? OR category LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	if category != "" {
		where = append(where, "category = ?")
		args = append(args, category)
	}
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY updated_at DESC, id DESC"
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		writeError(w, err)
		return
	}
	var list []*templateRow
	for rows.Next() {
		row, err := scanTemplateRow(rows)
		if err != nil {
			continue
		}
		list = append(list, row)
	}
	rows.Close()
	// 先关闭结果集，再在 templateSummary 中查询版本数量，避免单连接 SQLite 发生嵌套查询死锁。
	out := make([]map[string]any, 0, len(list))
	for _, row := range list {
		out = append(out, s.templateSummary(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTemplateCreate(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	name := strings.TrimSpace(strOf(body["name"]))
	if name == "" {
		name = "未命名模板"
	}
	name = truncStr(name, 100)
	category := strings.TrimSpace(strOf(body["category"]))
	if category == "" {
		category = "未分类"
	}
	category = truncStr(category, 50)
	var doc Doc
	if body["doc"] != nil {
		doc, err = normalizeDocValue(body["doc"])
		if err != nil {
			writeError(w, httpErr(http.StatusBadRequest, err.Error()))
			return
		}
	} else {
		page := createPage(map[string]any{
			"widthMm":  body["widthMm"],
			"heightMm": body["heightMm"],
			"gapMm":    body["gapMm"],
			"dpi":      body["dpi"],
		})
		doc = Doc{Page: page, Objects: []map[string]any{}}
	}
	docJSON, _ := json.Marshal(doc)
	now := nowISO()
	res, err := s.db.Exec(`INSERT INTO templates (name, category, doc_json, width_mm, height_mm, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		name, category, string(docJSON), toFloat(doc.Page["widthMm"]), toFloat(doc.Page["heightMm"]), now, now)
	if err != nil {
		writeError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := s.insertTemplateVersion(id, doc); err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.templateFull(row))
}

func (s *Server) handleTemplateGet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.templateFull(row))
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (s *Server) handleTemplateUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	name := row.Name
	if v, ok := body["name"]; ok {
		name = truncStr(strings.TrimSpace(strOf(v)), 100)
		if name == "" {
			name = "未命名模板"
		}
	}
	category := row.Category
	if v, ok := body["category"]; ok {
		category = truncStr(strings.TrimSpace(strOf(v)), 50)
		if category == "" {
			category = "未分类"
		}
	}
	doc := parseDocJSON(row.DocJSON)
	docChanged := false
	if v, ok := body["doc"]; ok {
		nextDoc, err := normalizeDocValue(v)
		if err != nil {
			writeError(w, httpErr(http.StatusBadRequest, err.Error()))
			return
		}
		docChanged = jsonString(doc) != jsonString(nextDoc)
		doc = nextDoc
	}
	now := nowISO()
	_, err = s.db.Exec(`UPDATE templates SET name = ?, category = ?, doc_json = ?, width_mm = ?, height_mm = ?, updated_at = ? WHERE id = ?`,
		name, category, jsonString(doc), toFloat(doc.Page["widthMm"]), toFloat(doc.Page["heightMm"]), now, row.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	if docChanged {
		if err := s.insertTemplateVersion(row.ID, doc); err != nil {
			writeError(w, err)
			return
		}
	}
	updated, err := s.getTemplateRow(row.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.templateFull(updated))
}

func (s *Server) handleTemplateDelete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.db.Exec("DELETE FROM templates WHERE id = ?", row.ID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTemplateDuplicate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	doc := parseDocJSON(row.DocJSON)
	now := nowISO()
	name := truncStr(row.Name+" 副本", 100)
	res, err := s.db.Exec(`INSERT INTO templates (name, category, doc_json, width_mm, height_mm, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		name, row.Category, jsonString(doc), toFloat(doc.Page["widthMm"]), toFloat(doc.Page["heightMm"]), now, now)
	if err != nil {
		writeError(w, err)
		return
	}
	newID, _ := res.LastInsertId()
	if err := s.insertTemplateVersion(newID, doc); err != nil {
		writeError(w, err)
		return
	}
	created, err := s.getTemplateRow(newID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.templateFull(created))
}

func (s *Server) handleTemplateVersions(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	currentJSON := jsonString(parseDocJSON(row.DocJSON))
	rows, err := s.db.Query("SELECT id, doc_json, saved_at FROM template_versions WHERE template_id = ? ORDER BY id ASC", row.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	idx := 0
	for rows.Next() {
		idx++
		var vid int64
		var docJSON, savedAt string
		if err := rows.Scan(&vid, &docJSON, &savedAt); err != nil {
			continue
		}
		var doc any
		_ = json.Unmarshal([]byte(docJSON), &doc)
		same := false
		if normalized, e := normalizeDocValue(doc); e == nil {
			same = jsonString(normalized) == currentJSON
		}
		var widthMm, heightMm any = nil, nil
		var objectCount int
		summaryParts := []string{}
		if m, ok := doc.(map[string]any); ok {
			if page, ok := m["page"].(map[string]any); ok {
				widthMm = page["widthMm"]
				heightMm = page["heightMm"]
			}
			if objs, ok := m["objects"].([]any); ok {
				objectCount = len(objs)
				limit := len(objs)
				if limit > 6 {
					limit = 6
				}
				for _, o := range objs[:limit] {
					om, _ := o.(map[string]any)
					if om == nil {
						continue
					}
					typ := strOf(om["type"])
					label := TypeLabels[typ]
					if label == "" {
						label = typ
					}
					part := label
					if typ == "text" {
						part += "「" + truncStr(om["content"], 12) + "」"
					}
					summaryParts = append(summaryParts, part)
				}
			}
		}
		items = append(items, map[string]any{
			"id":            vid,
			"version":       idx,
			"savedAt":       savedAt,
			"widthMm":       widthMm,
			"heightMm":      heightMm,
			"objectCount":   objectCount,
			"objectSummary": strings.Join(summaryParts, "、"),
			"isCurrent":     same,
		})
	}
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleTemplateRestore(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	vid, err := pathID(r, "vid")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	var docJSON string
	err = s.db.QueryRow("SELECT doc_json FROM template_versions WHERE id = ? AND template_id = ?", vid, row.ID).Scan(&docJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			writeError(w, httpErr(http.StatusNotFound, "历史版本不存在"))
			return
		}
		writeError(w, err)
		return
	}
	var raw any
	parseErr := json.Unmarshal([]byte(docJSON), &raw)
	var doc Doc
	if parseErr == nil {
		doc, parseErr = normalizeDocValue(raw)
	}
	if parseErr != nil {
		writeError(w, httpErr(http.StatusBadRequest, "该历史版本数据已损坏，无法恢复"))
		return
	}
	now := nowISO()
	_, err = s.db.Exec("UPDATE templates SET doc_json = ?, width_mm = ?, height_mm = ?, updated_at = ? WHERE id = ?",
		jsonString(doc), toFloat(doc.Page["widthMm"]), toFloat(doc.Page["heightMm"]), now, row.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.insertTemplateVersion(row.ID, doc); err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.getTemplateRow(row.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.templateFull(updated))
}

var _ = fmt.Sprintf
