package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type mcpTool struct {
	Name        string
	Title       string
	Description string
	InputSchema map[string]any
	Handler     func(args map[string]any) (any, error)
}

func mcpSchemaObject(props map[string]any, required ...string) map[string]any {
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func mcpStrProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func mcpIntProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func mcpNumProp(desc string) map[string]any {
	return map[string]any{"type": "number", "description": desc}
}

func mcpRotationProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "enum": []any{0, 90, 180, 270}, "description": desc}
}

func mcpObjProp(desc string) map[string]any {
	return map[string]any{"type": "object", "description": desc, "additionalProperties": true}
}

func mcpRangeProp(desc string) map[string]any {
	return map[string]any{
		"description": desc,
		"anyOf": []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 1}},
			map[string]any{"type": "null"},
		},
	}
}

func mcpNullableIdProp(desc string) map[string]any {
	return map[string]any{
		"description": desc,
		"anyOf": []any{
			map[string]any{"type": "integer", "minimum": 1},
			map[string]any{"type": "null"},
		},
	}
}

func (s *Server) mcpTools() []mcpTool {
	return []mcpTool{
		{
			Name: "get_guide", Title: "使用指南",
			Description: "获取标签文档 JSON 结构、对象类型字段、占位符语法与推荐工作流程。首次使用或设计标签前请先调用。",
			InputSchema: mcpSchemaObject(map[string]any{}),
			Handler: func(args map[string]any) (any, error) {
				return mcpGuide, nil
			},
		},
		{
			Name: "list_templates", Title: "模板列表",
			Description: "按自定义排序列出标签模板（可按关键词/分类筛选）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"q":        mcpStrProp("按名称或分类搜索"),
				"category": mcpStrProp("分类筛选"),
			}),
			Handler: s.mcpToolListTemplates,
		},
		{
			Name: "get_template", Title: "获取模板",
			Description: "按模板 ID 获取完整模板，包括页面设置和全部对象 doc。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id": mcpIntProp("模板 ID"),
			}, "id"),
			Handler: s.mcpToolGetTemplate,
		},
		{
			Name: "create_template", Title: "新建模板",
			Description: "新建标签模板。可传 doc（严格校验），或只传 page 参数创建一个空白标签模板。",
			InputSchema: mcpSchemaObject(map[string]any{
				"name":     mcpStrProp("标签名称"),
				"category": mcpStrProp("分类，默认 未分类"),
				"page":     mcpObjProp("页面设置 { widthMm, heightMm, gapMm, dpi }（不传 doc 时使用）"),
				"doc":      mcpObjProp("完整标签文档 { page, objects }；传入时按严格规则校验"),
			}, "name"),
			Handler: s.mcpToolCreateTemplate,
		},
		{
			Name: "update_template", Title: "更新模板",
			Description: "更新模板名称、分类或文档 doc（doc 会严格校验；传 doc 且内容变化时自动生成新历史版本）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id":       mcpIntProp("模板 ID"),
				"name":     mcpStrProp("新标签名称"),
				"category": mcpStrProp("新分类"),
				"doc":      mcpObjProp("完整标签文档 { page, objects }"),
			}, "id"),
			Handler: s.mcpToolUpdateTemplate,
		},
		{
			Name: "delete_template", Title: "删除模板",
			Description: "删除指定模板（历史版本一并删除，打印记录保留）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id": mcpIntProp("模板 ID"),
			}, "id"),
			Handler: s.mcpToolDeleteTemplate,
		},
		{
			Name: "duplicate_template", Title: "复制模板",
			Description: "复制一份模板（名称加「副本」）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id": mcpIntProp("模板 ID"),
			}, "id"),
			Handler: s.mcpToolDuplicateTemplate,
		},
		{
			Name: "reorder_templates", Title: "模板自定义排序",
			Description: "按指定顺序更新标签模板的自定义排序（模板库拖拽排序的接口版本）。传入全部模板 ID 时按该顺序排列；只传部分 ID 时它们按新顺序占据原排序槽位，其余模板位置不变。",
			InputSchema: mcpSchemaObject(map[string]any{
				"ids": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "integer", "minimum": 1},
					"minItems":    1,
					"description": "按新顺序排列的模板 ID 数组",
				},
			}, "ids"),
			Handler: s.mcpToolReorderTemplates,
		},
		{
			Name: "list_template_versions", Title: "模板历史版本",
			Description: "列出模板的历史快照（最新在前）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"templateId": mcpIntProp("模板 ID"),
			}, "templateId"),
			Handler: s.mcpToolListTemplateVersions,
		},
		{
			Name: "restore_template_version", Title: "恢复历史版本",
			Description: "把模板回滚到指定历史版本（回滚本身也会生成新快照）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"templateId": mcpIntProp("模板 ID"),
				"versionId":  mcpIntProp("历史版本 ID（来自 list_template_versions 的 id，不是 version 序号）"),
			}, "templateId", "versionId"),
			Handler: s.mcpToolRestoreTemplateVersion,
		},
		{
			Name: "export_template_json", Title: "导出模板 JSON",
			Description: "导出模板为 tsc-label-template JSON（含内嵌图片 base64），返回文件名（tsc-标签名称.json）与 JSON 对象。",
			InputSchema: mcpSchemaObject(map[string]any{
				"templateId": mcpIntProp("模板 ID"),
			}, "templateId"),
			Handler: s.mcpToolExportTemplateJSON,
		},
		{
			Name: "import_template_json", Title: "导入模板 JSON",
			Description: "导入 tsc-label-template JSON 并严格校验，创建新模板。内嵌图片会自动落盘；未内嵌图片必须已在本机 data/uploads 存在。",
			InputSchema: mcpSchemaObject(map[string]any{
				"template": mcpObjProp("完整的导出 JSON 对象（format=tsc-label-template, version=1）"),
			}, "template"),
			Handler: s.mcpToolImportTemplateJSON,
		},
		{
			Name: "list_data_sources", Title: "数据源列表",
			Description: "列出所有数据源（含列名与记录数）。",
			InputSchema: mcpSchemaObject(map[string]any{}),
			Handler:     s.mcpToolListDataSources,
		},
		{
			Name: "get_data_source", Title: "获取数据源",
			Description: "获取数据源详情与记录（支持 limit/offset 分页，默认返回前 50 条）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id":     mcpIntProp("数据源 ID"),
				"limit":  mcpIntProp("返回记录数，默认 50"),
				"offset": mcpIntProp("起始偏移，默认 0"),
			}, "id"),
			Handler: s.mcpToolGetDataSource,
		},
		{
			Name: "save_data_source", Title: "保存数据源",
			Description: "新建或更新数据源（手动表格）。传入 id 为更新，省略 id 为新建；columns 为列名数组，rows 为对象数组。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id":   mcpIntProp("数据源 ID（更新时填写）"),
				"name": mcpStrProp("数据源名称；更新时可省略以保持原名"),
				"columns": map[string]any{
					"type": "array", "items": map[string]any{"type": "string"},
					"description": "列名数组（最多 100 列）；更新时可省略以保持原列",
				},
				"rows": map[string]any{
					"type": "array", "items": map[string]any{"type": "object", "additionalProperties": true},
					"description": "记录对象数组（最多 5000 行）；更新时可省略以保持原数据",
				},
				"type": map[string]any{"type": "string", "enum": []any{"manual", "csv"}, "description": "类型，默认 manual"},
			}),
			Handler: s.mcpToolSaveDataSource,
		},
		{
			Name: "import_csv_data_source", Title: "导入 CSV 数据源",
			Description: "从 CSV 文本创建数据源（第一行为列名，支持逗号/分号/Tab 分隔，最大 5MB、5000 行）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"name": mcpStrProp("数据源名称，省略用 CSV 数据源"),
				"csv":  mcpStrProp("CSV 文本内容"),
			}, "csv"),
			Handler: s.mcpToolImportCSVDataSource,
		},
		{
			Name: "delete_data_source", Title: "删除数据源",
			Description: "删除指定数据源。",
			InputSchema: mcpSchemaObject(map[string]any{
				"id": mcpIntProp("数据源 ID"),
			}, "id"),
			Handler: s.mcpToolDeleteDataSource,
		},
		{
			Name: "list_uploads", Title: "图片列表",
			Description: "列出本机 data/uploads 中已上传的图片文件（/uploads/...）。",
			InputSchema: mcpSchemaObject(map[string]any{}),
			Handler:     s.mcpToolListUploads,
		},
		{
			Name: "upload_image", Title: "上传图片",
			Description: "将 base64 图片上传到本机 data/uploads，返回 /uploads/ 路径，可在 image 对象中引用。支持 PNG/JPEG/GIF/BMP/WEBP，≤15MB。",
			InputSchema: mcpSchemaObject(map[string]any{
				"filename":   mcpStrProp("原文件名（用于推断扩展名），如 logo.png"),
				"mimeType":   mcpStrProp("图片 MIME 类型，如 image/png（filename 无扩展名时使用）"),
				"dataBase64": mcpStrProp("图片的 base64 数据，或 data:image/...;base64,... 形式"),
			}, "dataBase64"),
			Handler: s.mcpToolUploadImage,
		},
		{
			Name: "render_label_image", Title: "渲染标签图片",
			Description: "渲染单张标签为 PNG 图片并直接返回图片内容（用于检查排版效果）；支持数据源绑定字段与整张标签旋转。仅支持单张标签：记录范围需为 1 条且份数为 1。",
			InputSchema: mcpSchemaObject(map[string]any{
				"templateId":    mcpIntProp("模板 ID"),
				"dataSourceId":  mcpNullableIdProp("数据源 ID（可选）"),
				"recordRange":   mcpRangeProp("记录范围，1 起始，如 \"1\" 或 \"1-3,5\"；省略表示全部记录（仅限 1 条时可用）"),
				"sequenceStart": mcpIntProp("序列号起始值"),
				"scale":         mcpNumProp("导出倍率 1–4，默认 2（相对模板 DPI）"),
				"rotation":      mcpRotationProp("整张标签旋转角度（顺时针 0/90/180/270，默认 0）；90/270 会交换标签宽高，打印/PDF/PNG 一致生效"),
			}, "templateId"),
			Handler: s.mcpToolRenderLabelImage,
		},
		{
			Name: "print_label", Title: "提交打印任务",
			Description: "提交 TSPL 打印任务到宿主机打印机队列（支持整张标签旋转）。返回任务信息；状态 queued → sent → done/failed。注意 done 仅表示已成功提交到 Windows 打印队列。",
			InputSchema: mcpSchemaObject(map[string]any{
				"templateId":    mcpIntProp("模板 ID"),
				"dataSourceId":  mcpNullableIdProp("数据源 ID（可选）"),
				"recordRange":   mcpRangeProp("记录范围，1 起始，如 \"1-3\" 或 \"1,3,5\"；省略表示全部记录"),
				"copies":        mcpIntProp("每张标签重复份数（默认取打印设置）"),
				"sequenceStart": mcpIntProp("序列号起始值（默认取打印设置）"),
				"rotation":      mcpRotationProp("整张标签旋转角度（顺时针 0/90/180/270，默认 0）；90/270 会交换标签宽高，打印/PDF/PNG 一致生效"),
			}, "templateId"),
			Handler: s.mcpToolPrintLabel,
		},
		{
			Name: "list_print_jobs", Title: "打印任务列表",
			Description: "查看最近的打印任务日志与状态（最新在前）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"limit":  mcpIntProp("返回数量，默认 20"),
				"status": map[string]any{"type": "string", "enum": []any{"queued", "sent", "done", "failed"}, "description": "按状态筛选"},
			}),
			Handler: s.mcpToolListPrintJobs,
		},
		{
			Name: "retry_print_job", Title: "重试打印任务",
			Description: "重试失败或已完成的打印任务（优先复用原 TSPL 载荷重新发送）。",
			InputSchema: mcpSchemaObject(map[string]any{
				"jobId": mcpIntProp("原打印任务 ID"),
			}, "jobId"),
			Handler: s.mcpToolRetryPrintJob,
		},
	}
}

func mcpToolNames() []string {
	tools := (&Server{}).mcpTools()
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

func (s *Server) mcpFindTool(name string) *mcpTool {
	if name == "" {
		return nil
	}
	tools := s.mcpTools()
	for i := range tools {
		if tools[i].Name == name {
			return &tools[i]
		}
	}
	return nil
}

// ==================== 参数辅助 ====================

func mcpGetString(args map[string]any, key string, required bool, maxLen int) (string, bool, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		if required {
			return "", false, fmt.Errorf("缺少必填参数：%s", key)
		}
		return "", false, nil
	}
	str, ok := raw.(string)
	if !ok {
		return "", false, fmt.Errorf("%s 必须为字符串", key)
	}
	if maxLen > 0 && len([]rune(str)) > maxLen {
		return "", false, fmt.Errorf("%s 长度不能超过 %d 个字符", key, maxLen)
	}
	return str, true, nil
}

func mcpGetInt(args map[string]any, key string, required bool, min, max int64) (int64, bool, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		if required {
			return 0, false, fmt.Errorf("缺少必填参数：%s", key)
		}
		return 0, false, nil
	}
	var f float64
	switch v := raw.(type) {
	case float64:
		f = v
	case float32:
		f = float64(v)
	case int:
		f = float64(v)
	case int64:
		f = float64(v)
	case json.Number:
		var err error
		f, err = v.Float64()
		if err != nil {
			return 0, false, fmt.Errorf("%s 必须为整数", key)
		}
	default:
		return 0, false, fmt.Errorf("%s 必须为整数", key)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Floor(f) != f {
		return 0, false, fmt.Errorf("%s 必须为整数", key)
	}
	n := int64(f)
	if n < min || (max > 0 && n > max) {
		if max > 0 {
			return 0, false, fmt.Errorf("%s 必须在 %d–%d 之间", key, min, max)
		}
		return 0, false, fmt.Errorf("%s 必须大于等于 %d", key, min)
	}
	return n, true, nil
}

func mcpGetNumber(args map[string]any, key string, min, max float64) (float64, bool, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		return 0, false, nil
	}
	f, ok := numericValue(raw)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false, fmt.Errorf("%s 必须为数字", key)
	}
	if f < min || f > max {
		return 0, false, fmt.Errorf("%s 必须在 %s–%s 之间", key, jsNumberString(min), jsNumberString(max))
	}
	return f, true, nil
}

func mcpGetObject(args map[string]any, key string, required bool) (map[string]any, bool, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		if required {
			return nil, false, fmt.Errorf("缺少必填参数：%s", key)
		}
		return nil, false, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("%s 必须为对象", key)
	}
	return m, true, nil
}

func mcpGetRange(args map[string]any, key string) (any, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case string:
		return v, nil
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			f, ok := numericValue(item)
			if !ok || f < 1 || math.Floor(f) != f {
				return nil, fmt.Errorf("%s 中的记录序号必须为正整数", key)
			}
			out = append(out, int64(f))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%s 必须为字符串、正整数数组或 null", key)
	}
}

func mcpGetStringSlice(args map[string]any, key string) ([]string, bool, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil, false, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, false, fmt.Errorf("%s 必须为字符串数组", key)
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, false, fmt.Errorf("%s 必须为字符串数组", key)
		}
		out = append(out, s)
	}
	return out, true, nil
}

// ==================== 模板 ====================

func (s *Server) mcpToolListTemplates(args map[string]any) (any, error) {
	q, _, err := mcpGetString(args, "q", false, 0)
	if err != nil {
		return nil, err
	}
	category, _, err := mcpGetString(args, "category", false, 0)
	if err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	category = strings.TrimSpace(category)
	sqlStr := "SELECT id, name, category, doc_json, width_mm, height_mm, sort_order, created_at, updated_at FROM templates"
	var where []string
	var dbArgs []any
	if q != "" {
		where = append(where, "(name LIKE ? OR category LIKE ?)")
		dbArgs = append(dbArgs, "%"+q+"%", "%"+q+"%")
	}
	if category != "" {
		where = append(where, "category = ?")
		dbArgs = append(dbArgs, category)
	}
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY sort_order ASC, id ASC"
	rows, err := s.db.Query(sqlStr, dbArgs...)
	if err != nil {
		return nil, err
	}
	var list []*templateRow
	for rows.Next() {
		row, scanErr := scanTemplateRow(rows)
		if scanErr == nil {
			list = append(list, row)
		}
	}
	rows.Close()
	out := make([]map[string]any, 0, len(list))
	for _, row := range list {
		out = append(out, s.templateSummary(row))
	}
	return out, nil
}

func (s *Server) mcpToolReorderTemplates(args map[string]any) (any, error) {
	raw, ok := args["ids"]
	if !ok || raw == nil {
		return nil, fmt.Errorf("缺少必填参数：ids")
	}
	res, err := s.reorderTemplates(raw)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "模板顺序已更新", "order": res["order"]}, nil
}

func (s *Server) mcpToolGetTemplate(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "id", true, 1, 0)
	if err != nil {
		return nil, err
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		return nil, err
	}
	return s.templateFull(row), nil
}

func (s *Server) strictDocForMcp(name string, doc any) (Doc, error) {
	parsed, err := parseTemplateImport(map[string]any{
		"format":  templateJSONFormat,
		"version": float64(templateJSONVersion),
		"name":    name,
		"doc":     doc,
	})
	if err != nil {
		return Doc{}, fmt.Errorf("标签文档校验失败：%s", err.Error())
	}
	return parsed.Doc, nil
}

func (s *Server) assertReferencedImagesExist(doc Doc) error {
	var missing []string
	seen := map[string]bool{}
	for _, obj := range doc.Objects {
		if strOf(obj["type"]) != "image" {
			continue
		}
		src := strOf(obj["src"])
		if src == "" || seen[src] {
			continue
		}
		base := filepath.Base(src)
		full := filepath.Join(s.cfg.UploadDir, base)
		if info, err := os.Stat(full); err != nil || info.IsDir() {
			seen[src] = true
			missing = append(missing, src)
		}
	}
	if len(missing) > 0 {
		return httpErr(http.StatusBadRequest, "以下图片文件不存在，请先用 upload_image 上传："+strings.Join(missing, "、"))
	}
	return nil
}

func (s *Server) mcpInsertTemplate(name, category string, doc Doc) (*templateRow, error) {
	now := nowISO()
	id, err := s.insertTemplate(name, category, doc, now)
	if err != nil {
		return nil, err
	}
	if err := s.insertTemplateVersion(id, doc); err != nil {
		_, _ = s.db.Exec("DELETE FROM templates WHERE id = ?", id)
		return nil, err
	}
	return s.getTemplateRow(id)
}

func (s *Server) mcpToolCreateTemplate(args map[string]any) (any, error) {
	name, _, err := mcpGetString(args, "name", true, 100)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("name 不能为空")
	}
	category := "未分类"
	if cat, present, err := mcpGetString(args, "category", false, 50); err != nil {
		return nil, err
	} else if present {
		if c := strings.TrimSpace(cat); c != "" {
			category = c
		}
	}
	var doc Doc
	docArg, hasDoc, err := mcpGetObject(args, "doc", false)
	if err != nil {
		return nil, err
	}
	if hasDoc {
		doc, err = s.strictDocForMcp(name, docArg)
		if err != nil {
			return nil, err
		}
		if err := s.assertReferencedImagesExist(doc); err != nil {
			return nil, err
		}
	} else {
		pageArg, _, err := mcpGetObject(args, "page", false)
		if err != nil {
			return nil, err
		}
		rawPage := map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 2.0, "dpi": 203.0}
		for _, key := range []string{"widthMm", "heightMm", "gapMm", "dpi"} {
			if pageArg != nil {
				if v, ok := pageArg[key]; ok && v != nil {
					rawPage[key] = v
				}
			}
		}
		doc, err = s.strictDocForMcp(name, map[string]any{"page": rawPage, "objects": []any{}})
		if err != nil {
			return nil, err
		}
	}
	row, err := s.mcpInsertTemplate(name, category, doc)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "模板已创建", "template": s.templateFull(row)}, nil
}

func (s *Server) mcpToolUpdateTemplate(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "id", true, 1, 0)
	if err != nil {
		return nil, err
	}
	existing, err := s.getTemplateRow(id)
	if err != nil {
		return nil, err
	}
	nameVal, hasName, err := mcpGetString(args, "name", false, 100)
	if err != nil {
		return nil, err
	}
	catVal, hasCat, err := mcpGetString(args, "category", false, 50)
	if err != nil {
		return nil, err
	}
	docArg, hasDoc, err := mcpGetObject(args, "doc", false)
	if err != nil {
		return nil, err
	}
	if !hasName && !hasCat && !hasDoc {
		return nil, fmt.Errorf("请至少提供 name、category、doc 之一")
	}
	finalName := existing.Name
	if hasName {
		n := strings.TrimSpace(nameVal)
		if n == "" {
			n = "未命名模板"
		}
		finalName = string([]rune(n)[:minInt(len([]rune(n)), 100)])
		if finalName == "" {
			return nil, fmt.Errorf("name 不能为空")
		}
	}
	finalCat := existing.Category
	if hasCat {
		c := strings.TrimSpace(catVal)
		if c == "" {
			c = "未分类"
		}
		if len([]rune(c)) > 50 {
			c = string([]rune(c)[:50])
		}
		finalCat = c
	}
	doc := parseDocJSON(existing.DocJSON)
	docChanged := false
	if hasDoc {
		nextDoc, err := s.strictDocForMcp(finalName, docArg)
		if err != nil {
			return nil, err
		}
		if err := s.assertReferencedImagesExist(nextDoc); err != nil {
			return nil, err
		}
		docChanged = jsonString(doc) != jsonString(nextDoc)
		doc = nextDoc
	}
	now := nowISO()
	_, err = s.db.Exec(`UPDATE templates SET name = ?, category = ?, doc_json = ?, width_mm = ?, height_mm = ?, updated_at = ? WHERE id = ?`,
		finalName, finalCat, jsonString(doc), toFloat(doc.Page["widthMm"]), toFloat(doc.Page["heightMm"]), now, existing.ID)
	if err != nil {
		return nil, err
	}
	if docChanged {
		if err := s.insertTemplateVersion(existing.ID, doc); err != nil {
			return nil, err
		}
	}
	row, err := s.getTemplateRow(existing.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "模板已更新", "template": s.templateFull(row)}, nil
}

func (s *Server) mcpToolDeleteTemplate(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "id", true, 1, 0)
	if err != nil {
		return nil, err
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec("DELETE FROM templates WHERE id = ?", row.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Server) mcpToolDuplicateTemplate(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "id", true, 1, 0)
	if err != nil {
		return nil, err
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		return nil, err
	}
	doc := parseDocJSON(row.DocJSON)
	newName := row.Name + " 副本"
	if r := []rune(newName); len(r) > 100 {
		newName = string(r[:100])
	}
	created, err := s.mcpInsertTemplate(newName, row.Category, doc)
	if err != nil {
		return nil, err
	}
	return s.templateFull(created), nil
}

func (s *Server) mcpListVersions(templateID int64) ([]map[string]any, error) {
	row, err := s.getTemplateRow(templateID)
	if err != nil {
		return nil, err
	}
	currentJSON := jsonString(parseDocJSON(row.DocJSON))
	rows, err := s.db.Query("SELECT id, doc_json, saved_at FROM template_versions WHERE template_id = ? ORDER BY id ASC", row.ID)
	if err != nil {
		return nil, err
	}
	type verRec struct {
		id      int64
		docJSON string
		savedAt string
	}
	var recs []verRec
	for rows.Next() {
		var r verRec
		if err := rows.Scan(&r.id, &r.docJSON, &r.savedAt); err == nil {
			recs = append(recs, r)
		}
	}
	rows.Close()
	items := []map[string]any{}
	for idx, v := range recs {
		var doc any
		_ = json.Unmarshal([]byte(v.docJSON), &doc)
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
			"id":            v.id,
			"version":       idx + 1,
			"savedAt":       v.savedAt,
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
	return items, nil
}

func (s *Server) mcpToolListTemplateVersions(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "templateId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	return s.mcpListVersions(id)
}

func (s *Server) mcpRestoreVersion(templateID, versionID int64) (*templateRow, error) {
	row, err := s.getTemplateRow(templateID)
	if err != nil {
		return nil, err
	}
	var docJSON string
	err = s.db.QueryRow("SELECT doc_json FROM template_versions WHERE id = ? AND template_id = ?", versionID, row.ID).Scan(&docJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, httpErr(http.StatusNotFound, "历史版本不存在")
		}
		return nil, err
	}
	var raw any
	parseErr := json.Unmarshal([]byte(docJSON), &raw)
	var doc Doc
	if parseErr == nil {
		doc, parseErr = normalizeDocValue(raw)
	}
	if parseErr != nil {
		return nil, httpErr(http.StatusBadRequest, "该历史版本数据已损坏，无法恢复")
	}
	now := nowISO()
	if _, err := s.db.Exec("UPDATE templates SET doc_json = ?, width_mm = ?, height_mm = ?, updated_at = ? WHERE id = ?",
		jsonString(doc), toFloat(doc.Page["widthMm"]), toFloat(doc.Page["heightMm"]), now, row.ID); err != nil {
		return nil, err
	}
	if err := s.insertTemplateVersion(row.ID, doc); err != nil {
		return nil, err
	}
	return s.getTemplateRow(row.ID)
}

func (s *Server) mcpToolRestoreTemplateVersion(args map[string]any) (any, error) {
	tid, _, err := mcpGetInt(args, "templateId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	vid, _, err := mcpGetInt(args, "versionId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	row, err := s.mcpRestoreVersion(tid, vid)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "已恢复到指定版本", "template": s.templateFull(row)}, nil
}

func guessImageMimeBySrc(src string) string {
	ext := strings.ToLower(filepath.Ext(src))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}

func (s *Server) buildExportPayloadForMcp(templateID int64) (map[string]any, error) {
	row, err := s.getTemplateRow(templateID)
	if err != nil {
		return nil, err
	}
	doc := parseDocJSON(row.DocJSON)
	payload := map[string]any{
		"format":     templateJSONFormat,
		"version":    templateJSONVersion,
		"exportedAt": nowISO(),
		"name":       row.Name,
		"category":   row.Category,
		"doc":        doc,
		"images":     map[string]any{},
	}
	images := payload["images"].(map[string]any)
	seen := map[string]bool{}
	for _, obj := range doc.Objects {
		if strOf(obj["type"]) != "image" {
			continue
		}
		src := strOf(obj["src"])
		if src == "" || seen[src] {
			continue
		}
		seen[src] = true
		base := filepath.Base(src)
		full := filepath.Join(s.cfg.UploadDir, base)
		buf, readErr := os.ReadFile(full)
		if readErr != nil {
			return nil, httpErr(http.StatusBadRequest, fmt.Sprintf("导出失败：图片文件不存在（%s）", src))
		}
		mime := guessImageMimeBySrc(src)
		images[src] = map[string]any{
			"mime": mime,
			"data": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(buf),
		}
	}
	filename := "tsc-" + sanitizeFilename(row.Name) + ".json"
	return map[string]any{"filename": filename, "json": payload}, nil
}

func (s *Server) mcpToolExportTemplateJSON(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "templateId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	return s.buildExportPayloadForMcp(id)
}

func (s *Server) mcpToolImportTemplateJSON(args map[string]any) (any, error) {
	tplArg, _, err := mcpGetObject(args, "template", true)
	if err != nil {
		return nil, err
	}
	row, err := s.importTemplatePayload(tplArg)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "模板已导入", "template": s.templateFull(row)}, nil
}

// ==================== 数据源 ====================

func (s *Server) mcpGetDsRow(id int64) (*dataSourceRow, error) {
	row, err := scanDataSourceRow(s.db.QueryRow("SELECT id, name, type, columns_json, rows_json, updated_at FROM data_sources WHERE id = ?", id))
	if err != nil {
		return nil, fmt.Errorf("数据源不存在：%d", id)
	}
	return row, nil
}

func (s *Server) mcpToolListDataSources(args map[string]any) (any, error) {
	rows, err := s.db.Query("SELECT id, name, type, columns_json, rows_json, updated_at FROM data_sources ORDER BY updated_at DESC, id DESC")
	if err != nil {
		return nil, err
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
	return out, nil
}

func (s *Server) mcpToolGetDataSource(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "id", true, 1, 0)
	if err != nil {
		return nil, err
	}
	limit, hasLimit, err := mcpGetInt(args, "limit", false, 1, 500)
	if err != nil {
		return nil, err
	}
	if !hasLimit {
		limit = 50
	}
	offset, hasOffset, err := mcpGetInt(args, "offset", false, 0, 0)
	if err != nil {
		return nil, err
	}
	if !hasOffset {
		offset = 0
	}
	row, err := s.mcpGetDsRow(id)
	if err != nil {
		return nil, err
	}
	columns, rows := parseDataSourceRow(row)
	start := int(offset)
	if start > len(rows) {
		start = len(rows)
	}
	end := start + int(limit)
	if end > len(rows) {
		end = len(rows)
	}
	return map[string]any{
		"id":        row.ID,
		"name":      row.Name,
		"type":      row.Type,
		"columns":   columns,
		"totalRows": len(rows),
		"offset":    offset,
		"limit":     limit,
		"rows":      rows[start:end],
		"updatedAt": row.UpdatedAt,
	}, nil
}

func (s *Server) mcpToolSaveDataSource(args map[string]any) (any, error) {
	var existing *dataSourceRow
	idVal, hasID, err := mcpGetInt(args, "id", false, 1, 0)
	if err != nil {
		return nil, err
	}
	if hasID {
		existing, err = s.mcpGetDsRow(idVal)
		if err != nil {
			return nil, err
		}
	}
	oldColumns := []string{}
	oldRows := []map[string]any{}
	if existing != nil {
		oldColumns, oldRows = parseDataSourceRow(existing)
	}
	nameVal, hasName, err := mcpGetString(args, "name", false, 100)
	if err != nil {
		return nil, err
	}
	name := ""
	if hasName {
		name = strings.TrimSpace(nameVal)
		if len([]rune(name)) > 100 {
			name = string([]rune(name)[:100])
		}
	} else if existing != nil {
		name = existing.Name
	}
	if name == "" {
		name = "未命名数据源"
	}
	var columns []string
	if cols, present, err := mcpGetStringSlice(args, "columns"); err != nil {
		return nil, err
	} else if present {
		arr := make([]any, len(cols))
		for i, c := range cols {
			arr[i] = c
		}
		columns = normalizeColumns(arr)
	} else if existing != nil {
		columns = oldColumns
	} else {
		columns = []string{"字段1", "字段2"}
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("至少需要一个字段列 columns")
	}
	var rows []map[string]any
	if rawRows, ok := args["rows"]; ok && rawRows != nil {
		rows = normalizeRows(rawRows, columns)
	} else if existing != nil {
		oldAsAny := make([]any, len(oldRows))
		for i, r := range oldRows {
			oldAsAny[i] = r
		}
		rows = normalizeRows(oldAsAny, columns)
	} else {
		rows = []map[string]any{}
	}
	typ := "manual"
	if existing != nil {
		typ = existing.Type
	}
	if rawType, ok := args["type"].(string); ok && rawType == "csv" {
		typ = "csv"
	} else if existing == nil {
		if rawType, ok := args["type"].(string); ok && rawType == "manual" {
			typ = "manual"
		}
	}
	now := nowISO()
	colsJSON := jsonString(columns)
	rowsJSON := jsonString(rows)
	var dsID int64
	if existing != nil {
		if _, err := s.db.Exec("UPDATE data_sources SET name = ?, type = ?, columns_json = ?, rows_json = ?, updated_at = ? WHERE id = ?",
			name, typ, colsJSON, rowsJSON, now, existing.ID); err != nil {
			return nil, err
		}
		dsID = existing.ID
	} else {
		res, err := s.db.Exec("INSERT INTO data_sources (name, type, columns_json, rows_json, updated_at) VALUES (?, ?, ?, ?, ?)",
			name, typ, colsJSON, rowsJSON, now)
		if err != nil {
			return nil, err
		}
		dsID, _ = res.LastInsertId()
	}
	row, err := s.mcpGetDsRow(dsID)
	if err != nil {
		return nil, err
	}
	msg := "数据源已创建"
	if hasID {
		msg = "数据源已更新"
	}
	return map[string]any{"message": msg, "dataSource": dataSourceSummary(row)}, nil
}

func (s *Server) mcpToolImportCSVDataSource(args map[string]any) (any, error) {
	csvText, _, err := mcpGetString(args, "csv", true, 0)
	if err != nil {
		return nil, err
	}
	if len(csvText) > 5*1024*1024 {
		return nil, fmt.Errorf("CSV 内容超过 5MB 限制")
	}
	nameVal, _, err := mcpGetString(args, "name", false, 100)
	if err != nil {
		return nil, err
	}
	table, err := csvToTable(csvText)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(nameVal)
	if len([]rune(name)) > 100 {
		name = string([]rune(name)[:100])
	}
	if name == "" {
		name = "CSV 数据源"
	}
	now := nowISO()
	res, err := s.db.Exec("INSERT INTO data_sources (name, type, columns_json, rows_json, updated_at) VALUES (?, 'csv', ?, ?, ?)",
		name, jsonString(table.Columns), jsonString(table.Rows), now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	row, err := s.mcpGetDsRow(id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "CSV 数据源已创建", "dataSource": dataSourceSummary(row)}, nil
}

func (s *Server) mcpToolDeleteDataSource(args map[string]any) (any, error) {
	id, _, err := mcpGetInt(args, "id", true, 1, 0)
	if err != nil {
		return nil, err
	}
	row, err := s.mcpGetDsRow(id)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec("DELETE FROM data_sources WHERE id = ?", row.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ==================== 图片 ====================

func (s *Server) mcpToolListUploads(args map[string]any) (any, error) {
	entries, err := os.ReadDir(s.cfg.UploadDir)
	if err != nil {
		return []map[string]any{}, nil
	}
	out := []map[string]any{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !uploadAllowedExt[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, map[string]any{
			"url":        "/uploads/" + name,
			"name":       name,
			"size":       info.Size(),
			"uploadedAt": info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i]["uploadedAt"].(string) > out[j]["uploadedAt"].(string)
	})
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

var mcpDataURLRe = regexp.MustCompile(`(?s)^data:([^;,]+)?;base64,(.*)$`)
var mcpWSRe = regexp.MustCompile(`\s+`)
var mcpBase64Re = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

var mcpExtByMime = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/jpg":  ".jpg",
	"image/gif":  ".gif",
	"image/bmp":  ".bmp",
	"image/webp": ".webp",
}

var mcpMimeByExt = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".bmp":  "image/bmp",
	".webp": "image/webp",
}

func (s *Server) mcpToolUploadImage(args map[string]any) (any, error) {
	rawData, _, err := mcpGetString(args, "dataBase64", true, 0)
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(rawData)
	dataPart := raw
	mimeFromPrefix := ""
	if m := mcpDataURLRe.FindStringSubmatch(raw); m != nil {
		mimeFromPrefix = strings.ToLower(strings.TrimSpace(m[1]))
		dataPart = m[2]
	}
	dataPart = mcpWSRe.ReplaceAllString(dataPart, "")
	if dataPart == "" || len(dataPart)%4 != 0 || !mcpBase64Re.MatchString(dataPart) {
		return nil, fmt.Errorf("dataBase64 不是有效的 base64 图片数据（可传 base64 或 data:image/...;base64,...）")
	}
	buf, err := base64.StdEncoding.DecodeString(dataPart)
	if err != nil {
		return nil, fmt.Errorf("dataBase64 不是有效的 base64 图片数据（可传 base64 或 data:image/...;base64,...）")
	}
	if len(buf) == 0 {
		return nil, fmt.Errorf("图片数据为空")
	}
	if len(buf) > 15*1024*1024 {
		return nil, fmt.Errorf("图片超过 15MB 限制")
	}
	filenameArg, _, _ := mcpGetString(args, "filename", false, 0)
	filenameArg = strings.TrimSpace(filenameArg)
	if filenameArg == "" {
		filenameArg = "image"
	}
	origName := path.Base(strings.ReplaceAll(filenameArg, "\\", "/"))
	ext := strings.ToLower(filepath.Ext(origName))
	if !uploadAllowedExt[ext] {
		mimeArg, _, _ := mcpGetString(args, "mimeType", false, 0)
		mimeKey := strings.ToLower(strings.TrimSpace(mimeArg))
		if mimeKey == "" {
			mimeKey = mimeFromPrefix
		}
		ext = mcpExtByMime[mimeKey]
	}
	if !uploadAllowedExt[ext] {
		return nil, fmt.Errorf("不支持的图片格式，仅支持 png / jpg / jpeg / gif / bmp / webp")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("图片无法解码，请确认是有效的图片文件")
	}
	randBytes := make([]byte, 5)
	_, _ = rand.Read(randBytes)
	fileName := "img_" + strconvFormatIntBase36(time.Now().UnixMilli()) + "_" + hex.EncodeToString(randBytes) + ext
	if err := os.WriteFile(filepath.Join(s.cfg.UploadDir, fileName), buf, 0o644); err != nil {
		return nil, err
	}
	mime := mcpMimeByExt[ext]
	if mime == "" {
		mime = "image/png"
	}
	return map[string]any{
		"message": "图片已上传",
		"upload": map[string]any{
			"url":    "/uploads/" + fileName,
			"name":   origName,
			"mime":   mime,
			"width":  cfg.Width,
			"height": cfg.Height,
			"size":   len(buf),
		},
	}, nil
}

func strconvFormatIntBase36(n int64) string {
	if n == 0 {
		return "0"
	}
	const chars = "0123456789abcdefghijklmnopqrstuvwxyz"
	neg := n < 0
	if neg {
		n = -n
	}
	var b [64]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = chars[n%36]
		n /= 36
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ==================== 渲染预览 ====================

func (s *Server) mcpToolRenderLabelImage(args map[string]any) (any, error) {
	templateID, _, err := mcpGetInt(args, "templateId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"templateId": templateID,
		"copies":     1,
	}
	if dsID, has, err := mcpGetInt(args, "dataSourceId", false, 1, 0); err != nil {
		return nil, err
	} else if has {
		body["dataSourceId"] = dsID
	}
	if rangeVal, err := mcpGetRange(args, "recordRange"); err != nil {
		return nil, err
	} else if rangeVal != nil {
		body["recordRange"] = rangeVal
	}
	if seq, has, err := mcpGetInt(args, "sequenceStart", false, -1_000_000_000, 1_000_000_000); err != nil {
		return nil, err
	} else if has {
		body["sequenceStart"] = seq
	}
	scaleVal := 2.0
	if sc, has, err := mcpGetNumber(args, "scale", 1, 4); err != nil {
		return nil, err
	} else if has {
		scaleVal = sc
	}
	if rot, has, err := mcpGetInt(args, "rotation", false, 0, 270); err != nil {
		return nil, err
	} else if has {
		body["rotation"] = rot
	}
	ctx, err := s.resolveJobParams(body)
	if err != nil {
		return nil, err
	}
	built, err := buildLabels(&ctx.Doc, ctx.DataSource, ctx.RecordRange, 1, ctx.SequenceStart, time.Now(), false)
	if err != nil {
		return nil, err
	}
	if built.TotalLabels != 1 {
		return nil, fmt.Errorf("render_label_image 仅支持单张标签（当前会生成 %d 张），请把 recordRange 限定为 1 条且 copies 为 1", built.TotalLabels)
	}
	pngRes, err := generateLabelImage(s.cfg, ctx.Doc.Page, built.Labels[0], scaleVal)
	if err != nil {
		return nil, err
	}
	var dsIDOut any = nil
	if ctx.DataSourceID != nil {
		dsIDOut = *ctx.DataSourceID
	}
	summary := map[string]any{
		"templateId":    ctx.TemplateID,
		"templateName":  ctx.TemplateName,
		"dataSourceId":  dsIDOut,
		"recordIndexes": built.RecordIndices,
		"rotation":      ctx.Rotation,
		"widthPx":       pngRes.Width,
		"heightPx":      pngRes.Height,
		"dpi":           int(math.Round(pngRes.DPI)),
	}
	return mcpToolResult{Content: []map[string]any{
		{"type": "text", "text": prettyJSONString(summary)},
		{"type": "image", "data": base64.StdEncoding.EncodeToString(pngRes.Buffer), "mimeType": "image/png"},
	}}, nil
}

// ==================== 打印 ====================

func (s *Server) mcpToolPrintLabel(args map[string]any) (any, error) {
	templateID, _, err := mcpGetInt(args, "templateId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"templateId": templateID}
	if dsID, has, err := mcpGetInt(args, "dataSourceId", false, 1, 0); err != nil {
		return nil, err
	} else if has {
		body["dataSourceId"] = dsID
	}
	if rangeVal, err := mcpGetRange(args, "recordRange"); err != nil {
		return nil, err
	} else if rangeVal != nil {
		body["recordRange"] = rangeVal
	}
	if copies, has, err := mcpGetInt(args, "copies", false, 1, 999); err != nil {
		return nil, err
	} else if has {
		body["copies"] = copies
	}
	if seq, has, err := mcpGetInt(args, "sequenceStart", false, -1_000_000_000, 1_000_000_000); err != nil {
		return nil, err
	} else if has {
		body["sequenceStart"] = seq
	}
	if rot, has, err := mcpGetInt(args, "rotation", false, 0, 270); err != nil {
		return nil, err
	} else if has {
		body["rotation"] = rot
	}
	job, err := s.createPrintJob(body)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "打印任务已提交", "job": job}, nil
}

func (s *Server) mcpToolListPrintJobs(args map[string]any) (any, error) {
	limit := int64(20)
	if v, has, err := mcpGetInt(args, "limit", false, 1, 500); err != nil {
		return nil, err
	} else if has {
		limit = v
	}
	statusVal, _, err := mcpGetString(args, "status", false, 0)
	if err != nil {
		return nil, err
	}
	if statusVal != "" {
		switch statusVal {
		case "queued", "sent", "done", "failed":
		default:
			return nil, fmt.Errorf("status 必须为 queued / sent / done / failed 之一")
		}
	}
	return s.listPrintJobs(int(limit), statusVal, nil)
}

func (s *Server) mcpToolRetryPrintJob(args map[string]any) (any, error) {
	jobID, _, err := mcpGetInt(args, "jobId", true, 1, 0)
	if err != nil {
		return nil, err
	}
	job, err := s.retryPrintJob(jobID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": "已创建重试任务", "job": job}, nil
}
