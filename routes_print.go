package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type jobParamsCtx struct {
	TemplateID     int64
	TemplateName   string
	Doc            Doc
	DataSourceID   *int64
	DataSourceName string
	DataSource     *DataSourceData
	Settings       Settings
	Copies         int
	SequenceStart  int
	RecordRange    any
	Rotation       int
}

func (s *Server) loadTemplateForPrint(idVal any) (*templateRow, Doc, error) {
	id, ok := toPositiveID(idVal)
	if !ok {
		return nil, Doc{}, httpErr(http.StatusBadRequest, "缺少模板 ID")
	}
	row, err := scanTemplateRow(s.db.QueryRow("SELECT id, name, category, doc_json, width_mm, height_mm, sort_order, created_at, updated_at FROM templates WHERE id = ?", id))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, Doc{}, httpErr(http.StatusNotFound, "模板不存在")
		}
		return nil, Doc{}, err
	}
	var raw any
	if err := json.Unmarshal([]byte(row.DocJSON), &raw); err != nil {
		return nil, Doc{}, httpErr(http.StatusInternalServerError, "模板数据损坏，无法读取")
	}
	doc, err := normalizeDocValue(raw)
	if err != nil {
		return nil, Doc{}, httpErr(http.StatusInternalServerError, "模板数据损坏，无法读取")
	}
	return row, doc, nil
}

func toPositiveID(v any) (int64, bool) {
	if v == nil {
		return 0, false
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return 0, false
	}
	f, ok := numericValue(v)
	if !ok {
		return 0, false
	}
	n := int64(f)
	if n <= 0 {
		return 0, false
	}
	return n, true
}

func (s *Server) loadDataSourceForPrint(idVal any) (*DataSourceData, error) {
	if idVal == nil {
		return nil, nil
	}
	if s, ok := idVal.(string); ok && strings.TrimSpace(s) == "" {
		return nil, nil
	}
	f, ok := numericValue(idVal)
	if !ok || int64(f) == 0 {
		return nil, nil
	}
	id := int64(f)
	row, err := s.getDataSourceRow(id)
	if err != nil {
		return nil, err
	}
	columns, rows := parseDataSourceRow(row)
	return &DataSourceData{ID: row.ID, Name: row.Name, Columns: columns, Rows: rows}, nil
}

func (s *Server) resolveJobParams(body map[string]any) (*jobParamsCtx, error) {
	settings := s.settings.Get()
	tpl, originalDoc, err := s.loadTemplateForPrint(body["templateId"])
	if err != nil {
		return nil, err
	}
	rotation, err := normalizePrintRotation(body["rotation"])
	if err != nil {
		return nil, err
	}
	doc, err := rotateDoc(originalDoc, rotation)
	if err != nil {
		return nil, err
	}
	ds, err := s.loadDataSourceForPrint(body["dataSourceId"])
	if err != nil {
		return nil, err
	}
	copies := 0
	if v, ok := body["copies"]; !ok || v == nil || (strOf(v) == "" && isString(v)) {
		copies = parseCopies(settings.DefaultCopies)
	} else {
		copies = parseCopies(v)
	}
	sequenceStart := settings.SequenceStart
	if v, ok := body["sequenceStart"]; ok && v != nil && !(isString(v) && strings.TrimSpace(strOf(v)) == "") {
		if f, ok := numericValue(v); ok {
			sequenceStart = int(jsRound(f))
		}
	}
	recordRange := body["recordRange"]
	if recordRange == nil || (isString(recordRange) && strings.TrimSpace(strOf(recordRange)) == "") {
		recordRange = nil
	}
	ctx := &jobParamsCtx{
		TemplateID:    tpl.ID,
		TemplateName:  tpl.Name,
		Doc:           doc,
		DataSource:    ds,
		Settings:      settings,
		Copies:        copies,
		SequenceStart: sequenceStart,
		RecordRange:   recordRange,
		Rotation:      rotation,
	}
	if ds != nil {
		id := ds.ID
		ctx.DataSourceID = &id
		ctx.DataSourceName = ds.Name
	}
	return ctx, nil
}

func isString(v any) bool {
	_, ok := v.(string)
	return ok
}

func formatJob(s *Server, row *JobRow) map[string]any {
	if row == nil {
		return nil
	}
	var recordRange any = nil
	if row.RecordRangeJSON != "" {
		_ = json.Unmarshal([]byte(row.RecordRangeJSON), &recordRange)
	}
	rotation := 0
	if row.ParamsJSON.Valid && row.ParamsJSON.String != "" {
		var params map[string]any
		if err := json.Unmarshal([]byte(row.ParamsJSON.String), &params); err == nil && params != nil {
			if r, err := normalizePrintRotation(params["rotation"]); err == nil {
				rotation = r
			}
		}
	}
	hasPayload := false
	if row.PayloadFile.Valid && row.PayloadFile.String != "" {
		if _, err := os.Stat(s.queue.jobFileFor(row.ID)); err == nil {
			hasPayload = true
		}
	}
	var templateID any
	if row.TemplateID.Valid {
		templateID = row.TemplateID.Int64
	}
	var dataSourceID any
	if row.DataSourceID.Valid {
		dataSourceID = row.DataSourceID.Int64
	}
	var errVal any
	if row.Error.Valid && row.Error.String != "" {
		errVal = row.Error.String
	}
	var finishedAt any
	if row.FinishedAt.Valid && row.FinishedAt.String != "" {
		finishedAt = row.FinishedAt.String
	}
	return map[string]any{
		"id":             row.ID,
		"templateId":     templateID,
		"templateName":   row.TemplateName,
		"dataSourceId":   dataSourceID,
		"dataSourceName": row.DataSourceName,
		"copies":         row.Copies,
		"totalLabels":    row.TotalLabels,
		"recordRange":    recordRange,
		"rotation":       rotation,
		"status":         row.Status,
		"payloadSummary": row.PayloadSummary,
		"error":          errVal,
		"createdAt":      row.CreatedAt,
		"finishedAt":     finishedAt,
		"hasPayload":     hasPayload,
	}
}

type jobMeta struct {
	TemplateID     int64
	TemplateName   string
	DataSourceID   *int64
	DataSourceName string
	Copies         int
	RecordRange    any
	ParamsJSON     map[string]any
}

func (s *Server) saveNewJob(meta jobMeta, payload []byte, summary string, totalLabels int) (*JobRow, error) {
	now := nowISO()
	rangeJSON := "null"
	if meta.RecordRange != nil {
		b, err := json.Marshal(meta.RecordRange)
		if err == nil {
			rangeJSON = string(b)
		}
	}
	paramsJSON := "{}"
	if meta.ParamsJSON != nil {
		if b, err := json.Marshal(meta.ParamsJSON); err == nil {
			paramsJSON = string(b)
		}
	}
	var dsID any
	if meta.DataSourceID != nil {
		dsID = *meta.DataSourceID
	}
	res, err := s.db.Exec(`INSERT INTO print_jobs
		(template_id, template_name, data_source_id, data_source_name, copies, total_labels, record_range_json,
		 status, payload_summary, params_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'queued', ?, ?, ?)`,
		meta.TemplateID, meta.TemplateName, dsID, meta.DataSourceName, meta.Copies, totalLabels, rangeJSON,
		summary, paramsJSON, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	fileName := fmt.Sprintf("job-%d.tspl", id)
	full := s.queue.jobFileFor(id)
	if err := os.WriteFile(full, payload, 0o644); err != nil {
		_, _ = s.db.Exec("DELETE FROM print_jobs WHERE id = ?", id)
		return nil, err
	}
	if _, err := s.db.Exec("UPDATE print_jobs SET payload_file = ? WHERE id = ?", fileName, id); err != nil {
		return nil, err
	}
	return getJobRow(s.db, id)
}

func (s *Server) createPrintJob(body map[string]any) (map[string]any, error) {
	ctx, err := s.resolveJobParams(body)
	if err != nil {
		return nil, err
	}
	payload, err := generatePrintPayload(s.cfg, &ctx.Doc, ctx.DataSource, ctx.RecordRange, ctx.Copies, ctx.SequenceStart, ctx.Settings)
	if err != nil {
		return nil, httpErr(http.StatusBadRequest, err.Error())
	}
	paramsJSON := map[string]any{
		"templateId":    ctx.TemplateID,
		"dataSourceId":  nil,
		"recordRange":   ctx.RecordRange,
		"copies":        ctx.Copies,
		"sequenceStart": ctx.SequenceStart,
		"rotation":      ctx.Rotation,
	}
	if ctx.DataSourceID != nil {
		paramsJSON["dataSourceId"] = *ctx.DataSourceID
	}
	summary := payload.Summary
	if note := rotationLabel(ctx.Rotation); note != "" {
		summary = summary + " · " + note
	}
	row, err := s.saveNewJob(jobMeta{
		TemplateID:     ctx.TemplateID,
		TemplateName:   ctx.TemplateName,
		DataSourceID:   ctx.DataSourceID,
		DataSourceName: ctx.DataSourceName,
		Copies:         ctx.Copies,
		RecordRange:    ctx.RecordRange,
		ParamsJSON:     paramsJSON,
	}, payload.Buffer, summary, payload.TotalLabels)
	if err != nil {
		return nil, err
	}
	s.queue.Enqueue(row.ID)
	return formatJob(s, row), nil
}

func (s *Server) handlePrint(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	job, err := s.createPrintJob(body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, job)
}

func (s *Server) listPrintJobs(limit int, status string, templateID *int64) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	status = strings.TrimSpace(status)
	var where []string
	var args []any
	if status != "" {
		where = append(where, "status = ?")
		args = append(args, status)
	}
	if templateID != nil {
		where = append(where, "template_id = ?")
		args = append(args, *templateID)
	}
	sqlStr := jobSelectColumns
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		row, err := scanJobRow(rows)
		if err != nil {
			continue
		}
		out = append(out, formatJob(s, row))
	}
	return out, nil
}

func (s *Server) handlePrintJobsList(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	var templateID *int64
	if tid := strings.TrimSpace(r.URL.Query().Get("templateId")); tid != "" {
		if id, err := strconv.ParseInt(tid, 10, 64); err == nil {
			templateID = &id
		}
	}
	out, err := s.listPrintJobs(limit, status, templateID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) mustJobRow(id int64) (*JobRow, error) {
	row, err := getJobRow(s.db, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, httpErr(http.StatusNotFound, "打印任务不存在")
		}
		return nil, err
	}
	return row, nil
}

func (s *Server) handlePrintJobGet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.mustJobRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, formatJob(s, row))
}

func (s *Server) handlePrintJobPayload(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.mustJobRow(id)
	if err != nil {
		writeError(w, err)
		return
	}
	full := s.queue.jobFileFor(row.ID)
	data, err := os.ReadFile(full)
	if err != nil {
		writeError(w, httpErr(http.StatusNotFound, "任务载荷文件不存在"))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="job-%d.tspl"`, row.ID))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) retryPrintJob(id int64) (map[string]any, error) {
	old, err := s.mustJobRow(id)
	if err != nil {
		return nil, err
	}
	if old.Status == "queued" || old.Status == "sent" {
		return nil, httpErr(http.StatusConflict, "该任务正在处理中，无法重试")
	}
	var params map[string]any
	if old.ParamsJSON.Valid && old.ParamsJSON.String != "" {
		_ = json.Unmarshal([]byte(old.ParamsJSON.String), &params)
	}
	if params == nil {
		return nil, httpErr(http.StatusBadRequest, "该任务缺少原始参数，无法重试")
	}
	if _, ok := toPositiveID(params["templateId"]); !ok {
		return nil, httpErr(http.StatusBadRequest, "该任务缺少原始参数，无法重试")
	}
	var recordRange any
	if old.RecordRangeJSON != "" {
		_ = json.Unmarshal([]byte(old.RecordRangeJSON), &recordRange)
	}
	oldFile := s.queue.jobFileFor(old.ID)
	if _, statErr := os.Stat(oldFile); statErr == nil {
		bytesData, err := os.ReadFile(oldFile)
		if err != nil {
			return nil, err
		}
		row, err := s.saveNewJob(jobMeta{
			TemplateID:     old.TemplateID.Int64,
			TemplateName:   old.TemplateName,
			DataSourceID:   nullableInt64Ptr(old.DataSourceID),
			DataSourceName: old.DataSourceName,
			Copies:         old.Copies,
			RecordRange:    recordRange,
			ParamsJSON:     params,
		}, bytesData, old.PayloadSummary, old.TotalLabels)
		if err != nil {
			return nil, err
		}
		s.queue.Enqueue(row.ID)
		return formatJob(s, row), nil
	}
	ctx, err := s.resolveJobParams(params)
	if err != nil {
		return nil, err
	}
	payload, err := generatePrintPayload(s.cfg, &ctx.Doc, ctx.DataSource, ctx.RecordRange, ctx.Copies, ctx.SequenceStart, ctx.Settings)
	if err != nil {
		return nil, httpErr(http.StatusBadRequest, err.Error())
	}
	summary := payload.Summary
	if note := rotationLabel(ctx.Rotation); note != "" {
		summary = summary + " · " + note
	}
	row, err := s.saveNewJob(jobMeta{
		TemplateID:     ctx.TemplateID,
		TemplateName:   ctx.TemplateName,
		DataSourceID:   ctx.DataSourceID,
		DataSourceName: ctx.DataSourceName,
		Copies:         ctx.Copies,
		RecordRange:    ctx.RecordRange,
		ParamsJSON:     params,
	}, payload.Buffer, summary, payload.TotalLabels)
	if err != nil {
		return nil, err
	}
	s.queue.Enqueue(row.ID)
	return formatJob(s, row), nil
}

func (s *Server) handlePrintJobRetry(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	job, err := s.retryPrintJob(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, job)
}

func nullableInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func (s *Server) handleExportImage(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, err := s.resolveJobParams(body)
	if err != nil {
		writeError(w, err)
		return
	}
	keepUnresolved, _ := body["keepUnresolved"].(bool)
	built, err := buildLabels(&ctx.Doc, ctx.DataSource, ctx.RecordRange, ctx.Copies, ctx.SequenceStart, time.Now(), keepUnresolved)
	if err != nil {
		writeError(w, httpErr(http.StatusBadRequest, err.Error()))
		return
	}
	if built.TotalLabels != 1 {
		writeError(w, httpErr(http.StatusBadRequest, fmt.Sprintf("导出图片仅支持单张标签（当前会生成 %d 张），请将记录范围限定为 1 条、份数设为 1；多张请使用 PDF 导出", built.TotalLabels)))
		return
	}
	pngRes, err := generateLabelImage(s.cfg, ctx.Doc.Page, built.Labels[0], body["scale"])
	if err != nil {
		writeError(w, httpErr(http.StatusBadRequest, err.Error()))
		return
	}
	name := ctx.TemplateName
	if name == "" {
		name = "标签"
	}
	safeName := sanitizeFilename(name)
	fallback := fmt.Sprintf("tsc-label-%d.png", ctx.TemplateID)
	utf8Name := url.PathEscape("tsc-" + safeName + ".png")
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fallback, utf8Name))
	w.Header().Set("Content-Length", strconv.Itoa(len(pngRes.Buffer)))
	w.Header().Set("X-Image-Width", strconv.Itoa(pngRes.Width))
	w.Header().Set("X-Image-Height", strconv.Itoa(pngRes.Height))
	w.Header().Set("X-Image-Dpi", strconv.Itoa(int(math.Round(pngRes.DPI))))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngRes.Buffer)
}

func (s *Server) handleExportPDF(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, err := s.resolveJobParams(body)
	if err != nil {
		writeError(w, err)
		return
	}
	built, err := buildLabels(&ctx.Doc, ctx.DataSource, ctx.RecordRange, ctx.Copies, ctx.SequenceStart, time.Now(), false)
	if err != nil {
		writeError(w, httpErr(http.StatusBadRequest, err.Error()))
		return
	}
	pdfBytes, err := generatePdf(s.cfg, &ctx.Doc, built.Labels, ctx.TemplateName)
	if err != nil {
		writeError(w, httpErr(http.StatusBadRequest, err.Error()))
		return
	}
	fallback := fmt.Sprintf("label-%d.pdf", ctx.TemplateID)
	utf8Name := url.PathEscape(ctx.TemplateName + ".pdf")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fallback, utf8Name))
	w.Header().Set("Content-Length", strconv.Itoa(len(pdfBytes)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdfBytes)
}
