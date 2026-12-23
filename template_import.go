package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	templateJSONFormat       = "tsc-label-template"
	templateJSONVersion      = 1
	templateImportMaxObjects = 1000
	importMaxImageBytes      = 15 * 1024 * 1024
	importMaxTotalImageBytes = 25 * 1024 * 1024
	importMaxImages          = 50
)

var importUploadRe = regexp.MustCompile(`^/uploads/[A-Za-z0-9._-]+$`)
var importIDRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var importDataURLRe = regexp.MustCompile(`^data:(image/[a-z+.-]+);base64,([A-Za-z0-9+/]+={0,2})$`)

var importAllowedMimes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/bmp": true, "image/webp": true,
}

var importMimeExt = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/bmp": ".bmp", "image/webp": ".webp",
}

var importTypes = []string{"text", "barcode", "qr", "line", "rect", "image"}
var importAligns = []string{"left", "center", "right"}
var importValigns = []string{"top", "middle", "bottom"}
var importFontWeights = []string{"normal", "bold"}
var importEccs = []string{"L", "M", "Q", "H"}
var importLineStyles = []string{"solid", "dashed", "dotted", "dashdot"}
var importFits = []string{"contain", "cover", "fill"}

type ImportImage struct {
	Mime   string
	Data   string
	Base64 string
}

type ParsedTemplateImport struct {
	Name     string
	Category string
	Doc      Doc
	Images   map[string]ImportImage
}

type templateImportValidator struct {
	errors []string
}

func (v *templateImportValidator) err(path, msg string) {
	if path != "" {
		v.errors = append(v.errors, path+"："+msg)
	} else {
		v.errors = append(v.errors, msg)
	}
}

func normalizeImportMime(m string) string {
	s := strings.ToLower(strings.TrimSpace(m))
	if s == "image/jpg" {
		return "image/jpeg"
	}
	return s
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func jsJSONStringifyValue(v any, present bool) string {
	if !present {
		return "undefined"
	}
	if v == nil {
		return "null"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "undefined"
	}
	return string(b)
}

func (v *templateImportValidator) readNum(src map[string]any, key, path string, def, min, max float64, hasDef, required, integer bool) float64 {
	raw, present := src[key]
	if !present || raw == nil {
		if required {
			v.err(path, "缺少必填字段")
			return 0
		}
		return def
	}
	num, ok := raw.(float64)
	if !ok || math.IsNaN(num) || math.IsInf(num, 0) {
		v.err(path, "必须为数字")
		if hasDef {
			return def
		}
		return 0
	}
	if integer && math.Floor(num) != num {
		v.err(path, "必须为整数")
	}
	if num < min || num > max {
		v.err(path, fmt.Sprintf("必须在 %s–%s 之间，当前为 %s", jsNumberString(min), jsNumberString(max), jsNumberString(num)))
		return clampFloat(num, min, max)
	}
	return num
}

func (v *templateImportValidator) readStr(src map[string]any, key, path, def string, maxLen int, required bool, hasMax bool) string {
	raw, present := src[key]
	if !present || raw == nil {
		if required {
			v.err(path, "缺少必填字段")
		}
		return def
	}
	s, ok := raw.(string)
	if !ok {
		v.err(path, "必须为字符串")
		return def
	}
	if hasMax && len([]rune(s)) > maxLen {
		v.err(path, fmt.Sprintf("长度不能超过 %d 个字符", maxLen))
		return string([]rune(s)[:maxLen])
	}
	return s
}

func (v *templateImportValidator) readEnum(src map[string]any, key, path, def string, list []string) string {
	raw, present := src[key]
	if !present || raw == nil {
		return def
	}
	s, ok := raw.(string)
	if !ok || !containsStr(list, s) {
		v.err(path, "必须为以下值之一："+strings.Join(list, " / "))
		return def
	}
	return s
}

func (v *templateImportValidator) readBool(src map[string]any, key, path string, def bool) bool {
	raw, present := src[key]
	if !present || raw == nil {
		return def
	}
	b, ok := raw.(bool)
	if !ok {
		v.err(path, "必须为布尔值 true / false")
		return def
	}
	return b
}

func (v *templateImportValidator) validateObject(raw any, path string, seenIDs map[string]bool) map[string]any {
	objRaw, ok := raw.(map[string]any)
	if !ok {
		v.err(path, "必须为对象")
		return nil
	}
	typ, ok := objRaw["type"].(string)
	if !ok || !containsStr(importTypes, typ) {
		v.err(path+".type", "必须为 "+strings.Join(importTypes, " / ")+" 之一")
		return nil
	}
	id := ""
	if rawID, ok := objRaw["id"].(string); !ok || !importIDRe.MatchString(rawID) {
		v.err(path+".id", "必须为 1–64 位字母、数字、下划线、点或短横线组成的字符串")
	} else if seenIDs[rawID] {
		v.err(path+".id", "与前面的对象重复："+rawID)
	} else {
		id = rawID
		seenIDs[rawID] = true
	}

	obj := map[string]any{
		"id":   id,
		"type": typ,
	}
	obj["x"] = v.readNum(objRaw, "x", path+".x", 0, -1000, 1000, false, true, false)
	obj["y"] = v.readNum(objRaw, "y", path+".y", 0, -1000, 1000, false, true, false)
	obj["w"] = v.readNum(objRaw, "w", path+".w", 20, 0, 2000, true, true, false)
	obj["h"] = v.readNum(objRaw, "h", path+".h", 10, 0, 2000, true, true, false)

	if rawRot, present := objRaw["rotation"]; !present || rawRot == nil {
		obj["rotation"] = 0.0
	} else if rot, ok := rawRot.(float64); !ok || (rot != 0 && rot != 90 && rot != 180 && rot != 270) {
		v.err(path+".rotation", "必须为 0 / 90 / 180 / 270 之一")
		obj["rotation"] = 0.0
	} else {
		obj["rotation"] = rot
	}

	switch typ {
	case "text":
		obj["content"] = v.readStr(objRaw, "content", path+".content", "", 5000, true, true)
		obj["fontSize"] = v.readNum(objRaw, "fontSize", path+".fontSize", 3.5, 0.5, 300, true, false, false)
		obj["fontWeight"] = v.readEnum(objRaw, "fontWeight", path+".fontWeight", "normal", importFontWeights)
		obj["lineHeight"] = v.readNum(objRaw, "lineHeight", path+".lineHeight", 1.25, 0.5, 5, true, false, false)
		obj["align"] = v.readEnum(objRaw, "align", path+".align", "left", importAligns)
		obj["valign"] = v.readEnum(objRaw, "valign", path+".valign", "top", importValigns)
		obj["wrap"] = v.readBool(objRaw, "wrap", path+".wrap", true)
	case "barcode":
		obj["symbology"] = v.readEnum(objRaw, "symbology", path+".symbology", "code128", symbologyValues())
		obj["content"] = v.readStr(objRaw, "content", path+".content", "", 1000, true, true)
		obj["humanReadable"] = v.readBool(objRaw, "humanReadable", path+".humanReadable", true)
	case "qr":
		obj["content"] = v.readStr(objRaw, "content", path+".content", "", 2000, true, true)
		obj["ecc"] = v.readEnum(objRaw, "ecc", path+".ecc", "M", importEccs)
	case "line":
		obj["strokeWidth"] = v.readNum(objRaw, "strokeWidth", path+".strokeWidth", 0.4, 0.05, 20, true, false, false)
		obj["lineStyle"] = v.readEnum(objRaw, "lineStyle", path+".lineStyle", "solid", importLineStyles)
		obj["dashLength"] = v.readNum(objRaw, "dashLength", path+".dashLength", 1.5, 0.1, 100, true, false, false)
		obj["gapLength"] = v.readNum(objRaw, "gapLength", path+".gapLength", 1.0, 0.1, 100, true, false, false)
	case "rect":
		obj["strokeWidth"] = v.readNum(objRaw, "strokeWidth", path+".strokeWidth", 0.4, 0.05, 20, true, false, false)
		obj["fill"] = v.readBool(objRaw, "fill", path+".fill", false)
	case "image":
		src := v.readStr(objRaw, "src", path+".src", "", 300, false, true)
		if src != "" && !importUploadRe.MatchString(src) {
			v.err(path+".src", "必须为 /uploads/ 下的图片路径或空字符串")
		}
		obj["src"] = src
		obj["fit"] = v.readEnum(objRaw, "fit", path+".fit", "contain", importFits)
		obj["threshold"] = v.readNum(objRaw, "threshold", path+".threshold", 128, 0, 255, true, false, true)
		obj["dither"] = v.readBool(objRaw, "dither", path+".dither", true)
		obj["invert"] = v.readBool(objRaw, "invert", path+".invert", false)
	}
	return obj
}

func symbologyValues() []string {
	out := make([]string, 0, len(Symbologies))
	for _, s := range Symbologies {
		out = append(out, s.Value)
	}
	return out
}

func parseTemplateImport(data any) (ParsedTemplateImport, error) {
	v := &templateImportValidator{}
	root, ok := data.(map[string]any)
	if !ok || root == nil {
		return ParsedTemplateImport{}, errors.New("JSON 根节点必须是一个对象，无法导入")
	}

	if f, _ := root["format"].(string); f != templateJSONFormat {
		v.err("format", `必须为 "`+templateJSONFormat+`"（请选择由本系统导出的模板 JSON 文件）`)
	}
	if ver, ok := root["version"].(float64); !ok || ver != templateJSONVersion {
		_, present := root["version"]
		v.err("version", "仅支持版本 "+strconv.Itoa(templateJSONVersion)+"，当前为 "+jsJSONStringifyValue(root["version"], present))
	}

	name := ""
	if rawName, present := root["name"]; !present || rawName == nil {
		v.err("name", "缺少必填字段（标签名称）")
	} else if s, ok := rawName.(string); !ok {
		v.err("name", "必须为字符串")
	} else {
		name = strings.TrimSpace(s)
		if name == "" {
			v.err("name", "标签名称不能为空")
		} else if len([]rune(name)) > 100 {
			v.err("name", "标签名称不能超过 100 个字符")
		}
	}
	category := "未分类"
	if rawCat, present := root["category"]; present && rawCat != nil {
		if s, ok := rawCat.(string); !ok {
			v.err("category", "必须为字符串")
		} else {
			c := strings.TrimSpace(s)
			if len([]rune(c)) > 50 {
				v.err("category", "分类不能超过 50 个字符")
			}
			if c != "" {
				category = c
			}
		}
	}

	page := map[string]any{"widthMm": 60.0, "heightMm": 40.0, "gapMm": 0.0, "dpi": 203.0}
	objects := []map[string]any{}
	rawDoc, docOK := root["doc"].(map[string]any)
	if !docOK {
		v.err("doc", "必须为对象（包含 page 与 objects）")
	} else {
		if rawPage, ok := rawDoc["page"].(map[string]any); !ok {
			v.err("doc.page", "必须为对象（包含 widthMm / heightMm / gapMm / dpi）")
		} else {
			page["widthMm"] = v.readNum(rawPage, "widthMm", "doc.page.widthMm", 0, 5, 1000, false, true, false)
			page["heightMm"] = v.readNum(rawPage, "heightMm", "doc.page.heightMm", 0, 5, 1000, false, true, false)
			page["gapMm"] = v.readNum(rawPage, "gapMm", "doc.page.gapMm", 0, 0, 100, true, false, false)
			page["dpi"] = v.readNum(rawPage, "dpi", "doc.page.dpi", 203, 100, 1200, true, false, true)
		}
		rawObjects, ok := rawDoc["objects"].([]any)
		if !ok {
			v.err("doc.objects", "必须为对象数组")
		} else {
			if len(rawObjects) > templateImportMaxObjects {
				v.err("doc.objects", fmt.Sprintf("对象数量不能超过 %d 个，当前为 %d 个", templateImportMaxObjects, len(rawObjects)))
			}
			seenIDs := map[string]bool{}
			limit := len(rawObjects)
			if limit > templateImportMaxObjects {
				limit = templateImportMaxObjects
			}
			for i := 0; i < limit; i++ {
				obj := v.validateObject(rawObjects[i], fmt.Sprintf("doc.objects[%d]", i), seenIDs)
				if obj != nil {
					objects = append(objects, obj)
				}
			}
		}
	}

	images := map[string]ImportImage{}
	if rawImages, present := root["images"]; present && rawImages != nil {
		imgMap, ok := rawImages.(map[string]any)
		if !ok {
			v.err("images", "必须为对象（键为原图片路径，值为 { mime, data }）")
		} else {
			keys := make([]string, 0, len(imgMap))
			for k := range imgMap {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if len(keys) > importMaxImages {
				v.err("images", fmt.Sprintf("内嵌图片数量不能超过 %d 张", importMaxImages))
			}
			totalBytes := 0
			limit := len(keys)
			if limit > importMaxImages {
				limit = importMaxImages
			}
			for i := 0; i < limit; i++ {
				key := keys[i]
				path := `images["` + key + `"]`
				if !importUploadRe.MatchString(key) {
					v.err(path, "键必须为 /uploads/ 下的图片路径")
					continue
				}
				item, ok := imgMap[key].(map[string]any)
				if !ok {
					v.err(path, "必须为对象 { mime, data }")
					continue
				}
				itemMime := normalizeImportMime(strOf(item["mime"]))
				if !importAllowedMimes[itemMime] {
					v.err(path+".mime", "必须为 png / jpeg / gif / bmp / webp")
					continue
				}
				dataStr, ok := item["data"].(string)
				if !ok {
					v.err(path+".data", "缺少 base64 图片数据（data:image/...;base64,...）")
					continue
				}
				m := importDataURLRe.FindStringSubmatch(dataStr)
				if m == nil {
					v.err(path+".data", "格式必须为 data:image/...;base64,<base64>")
					continue
				}
				dataMime := normalizeImportMime(m[1])
				if !importAllowedMimes[dataMime] {
					v.err(path+".data", "仅支持 PNG / JPEG / GIF / BMP / WEBP 图片")
					continue
				}
				if dataMime != itemMime {
					v.err(path+".mime", "与 data URL 中的图片类型（"+dataMime+"）不一致")
					continue
				}
				b64 := m[2]
				if len(b64)%4 != 0 {
					v.err(path+".data", "base64 长度无效")
					continue
				}
				padding := 0
				if strings.HasSuffix(b64, "==") {
					padding = 2
				} else if strings.HasSuffix(b64, "=") {
					padding = 1
				}
				nBytes := len(b64)*3/4 - padding
				if nBytes <= 0 {
					v.err(path+".data", "图片数据为空")
					continue
				}
				if nBytes > importMaxImageBytes {
					v.err(path+".data", "单张图片不能超过 15MB")
					continue
				}
				totalBytes += nBytes
				if totalBytes > importMaxTotalImageBytes {
					v.err("images", "内嵌图片总大小不能超过 25MB")
					break
				}
				images[key] = ImportImage{Mime: dataMime, Data: dataStr, Base64: b64}
			}
		}
	}

	if len(v.errors) > 0 {
		shown := v.errors
		if len(shown) > 8 {
			shown = shown[:8]
			shown = append(shown, fmt.Sprintf("……共 %d 处校验错误", len(v.errors)))
		}
		return ParsedTemplateImport{}, errors.New(strings.Join(shown, "\n"))
	}
	return ParsedTemplateImport{
		Name:     name,
		Category: category,
		Doc:      Doc{Page: page, Objects: objects},
		Images:   images,
	}, nil
}

// importTemplatePayload 校验并导入模板 JSON：内嵌图片重新落盘、改写 src，失败时清理已写入的新图片。
func (s *Server) importTemplatePayload(body map[string]any) (*templateRow, error) {
	parsed, err := parseTemplateImport(body)
	if err != nil {
		return nil, httpErr(http.StatusBadRequest, "JSON 校验失败："+err.Error())
	}

	referenced := []string{}
	seen := map[string]bool{}
	for _, obj := range parsed.Doc.Objects {
		if strOf(obj["type"]) == "image" {
			src := strOf(obj["src"])
			if src != "" && !seen[src] {
				seen[src] = true
				referenced = append(referenced, src)
			}
		}
	}

	savedFiles := []string{}
	srcMap := map[string]string{}
	cleanup := func() {
		for _, name := range savedFiles {
			_ = os.Remove(filepath.Join(s.cfg.UploadDir, name))
		}
	}

	for _, src := range referenced {
		if img, ok := parsed.Images[src]; ok {
			buf, decErr := base64.StdEncoding.DecodeString(img.Base64)
			if decErr != nil {
				cleanup()
				return nil, httpErr(http.StatusBadRequest, "内嵌图片数据无效："+src)
			}
			if len(buf) == 0 {
				cleanup()
				return nil, httpErr(http.StatusBadRequest, "内嵌图片数据为空："+src)
			}
			if len(buf) > importMaxImageBytes {
				cleanup()
				return nil, httpErr(http.StatusBadRequest, "内嵌图片超过 15MB 限制："+src)
			}
			cfg, _, decodeErr := image.DecodeConfig(bytes.NewReader(buf))
			if decodeErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
				cleanup()
				return nil, httpErr(http.StatusBadRequest, "内嵌图片无法解码，不是有效的图片文件："+src)
			}
			ext := importMimeExt[img.Mime]
			if ext == "" {
				ext = ".png"
			}
			randBytes := make([]byte, 5)
			_, _ = rand.Read(randBytes)
			fileName := "img_" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "_" + hex.EncodeToString(randBytes) + ext
			if err := os.WriteFile(filepath.Join(s.cfg.UploadDir, fileName), buf, 0o644); err != nil {
				cleanup()
				return nil, err
			}
			savedFiles = append(savedFiles, fileName)
			srcMap[src] = "/uploads/" + fileName
		} else {
			base := filepath.Base(src)
			full := filepath.Join(s.cfg.UploadDir, base)
			if info, statErr := os.Stat(full); statErr != nil || info.IsDir() {
				cleanup()
				return nil, httpErr(http.StatusBadRequest, fmt.Sprintf("图片 %s 在当前服务器不存在，且 JSON 中未内嵌对应图片数据", src))
			}
			srcMap[src] = "/uploads/" + base
		}
	}

	for _, obj := range parsed.Doc.Objects {
		if strOf(obj["type"]) != "image" {
			continue
		}
		src := strOf(obj["src"])
		if mapped, ok := srcMap[src]; ok {
			obj["src"] = mapped
		}
	}

	now := nowISO()
	res, err := s.db.Exec(`INSERT INTO templates (name, category, doc_json, width_mm, height_mm, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		parsed.Name, parsed.Category, jsonString(parsed.Doc), toFloat(parsed.Doc.Page["widthMm"]), toFloat(parsed.Doc.Page["heightMm"]), now, now)
	if err != nil {
		cleanup()
		return nil, err
	}
	id, _ := res.LastInsertId()
	if err := s.insertTemplateVersion(id, parsed.Doc); err != nil {
		cleanup()
		_, _ = s.db.Exec("DELETE FROM templates WHERE id = ?", id)
		return nil, err
	}
	row, err := s.getTemplateRow(id)
	if err != nil {
		cleanup()
		return nil, err
	}
	return row, nil
}

func (s *Server) handleTemplateImport(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := s.importTemplatePayload(body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.templateFull(row))
}
