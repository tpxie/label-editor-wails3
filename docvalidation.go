package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type Doc struct {
	Page    map[string]any   `json:"page"`
	Objects []map[string]any `json:"objects"`
}

func strOf(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(v)
	}
}

func toFloat(v any) float64 {
	if v == nil {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return 0
		}
		return f
	case bool:
		if t {
			return 1
		}
		return 0
	default:
		return 0
	}
}

func toFloatDef(v any, def float64) float64 {
	if v == nil {
		return def
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return def
	}
	f := toFloat(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return def
	}
	return f
}

func toFloatOr(v any, def float64) float64 {
	if v == nil {
		return def
	}
	f, ok := numericValue(v)
	if !ok {
		return def
	}
	return f
}

func numericValue(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return 0, false
		}
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func toBoolDef(v any, def bool) bool {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true" || t == "1"
	case float64:
		return t == 1
	case int:
		return t == 1
	}
	return false
}

func numClamp(v any, def, min, max float64) float64 {
	n := toFloatDef(v, def)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		n = def
	}
	if n < min {
		n = min
	}
	if n > max {
		n = max
	}
	return n
}

func truncStr(v any, max int) string {
	s := strOf(v)
	r := []rune(s)
	if max > 0 && len(r) > max {
		return string(r[:max])
	}
	return s
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

var imageSrcRe = regexp.MustCompile(`^/uploads/[A-Za-z0-9._-]+$`)

func normalizeDocValue(input any) (Doc, error) {
	in, ok := input.(map[string]any)
	if !ok || in == nil {
		return Doc{}, errors.New("文档内容无效")
	}
	pageInput := asMap(in["page"])
	page := createPage(pageInput)

	page["widthMm"] = clampFloat(toFloatDef(page["widthMm"], 60), 5, 1000)
	if toFloatDef(page["widthMm"], 0) == 0 {
		page["widthMm"] = 60.0
	}
	page["heightMm"] = clampFloat(toFloatDef(page["heightMm"], 40), 5, 1000)
	if toFloatDef(page["heightMm"], 0) == 0 {
		page["heightMm"] = 40.0
	}
	gap := toFloat(page["gapMm"])
	if gap == 0 {
		gap = 0
	}
	page["gapMm"] = clampFloat(gap, 0, 100)
	dpiRaw := toFloatDef(pageInput["dpi"], 0)
	dpi := math.Round(dpiRaw)
	if dpiRaw == 0 || dpi < 100 || dpi > 1200 {
		page["dpi"] = 203.0
	} else {
		page["dpi"] = dpi
	}

	objectsRaw, _ := in["objects"].([]any)
	if len(objectsRaw) > 1000 {
		return Doc{}, errors.New("对象数量过多（最多 1000 个）")
	}
	usedIds := map[string]bool{}
	objects := make([]map[string]any, 0, len(objectsRaw))
	for _, raw := range objectsRaw {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		obj := normalizeObject(m, usedIds)
		if obj != nil {
			objects = append(objects, obj)
		}
	}
	return Doc{Page: page, Objects: objects}, nil
}

func createPage(overrides map[string]any) map[string]any {
	if overrides == nil {
		overrides = map[string]any{}
	}
	dpi := toFloat(overrides["dpi"])
	if dpi == 0 {
		dpi = 203
	}
	return map[string]any{
		"widthMm":  clampFloat(toFloatDef(overrides["widthMm"], 60), 10, 500),
		"heightMm": clampFloat(toFloatDef(overrides["heightMm"], 40), 10, 500),
		"gapMm":    clampFloat(toFloatDef(overrides["gapMm"], 2), 0, 50),
		"dpi":      dpi,
	}
}

func clampFloat(n, lo, hi float64) float64 {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

func normalizeObject(raw map[string]any, usedIds map[string]bool) map[string]any {
	if raw == nil {
		return nil
	}
	typ := strOf(raw["type"])
	switch typ {
	case "text", "barcode", "qr", "line", "rect", "image":
	default:
		return nil
	}
	id := strings.TrimSpace(truncStr(raw["id"], 64))
	if id == "" || usedIds[id] {
		id = newID("o")
	}
	usedIds[id] = true

	base := map[string]any{
		"id":       id,
		"type":     typ,
		"x":        numClamp(raw["x"], 0, -1000, 1000),
		"y":        numClamp(raw["y"], 0, -1000, 1000),
		"w":        numClamp(raw["w"], 20, 0, 2000),
		"h":        numClamp(raw["h"], 10, 0, 2000),
		"rotation": normDeg(toFloat(raw["rotation"])),
	}

	switch typ {
	case "text":
		align := strOf(raw["align"])
		if align != "left" && align != "center" && align != "right" {
			align = "left"
		}
		valign := strOf(raw["valign"])
		if valign != "top" && valign != "middle" && valign != "bottom" {
			valign = "top"
		}
		weight := "normal"
		if strOf(raw["fontWeight"]) == "bold" {
			weight = "bold"
		}
		base["content"] = truncStr(raw["content"], 5000)
		base["fontSize"] = numClamp(raw["fontSize"], 3.5, 0.5, 300)
		base["fontWeight"] = weight
		base["lineHeight"] = numClamp(raw["lineHeight"], 1.25, 0.5, 5)
		base["align"] = align
		base["valign"] = valign
		base["wrap"] = toBoolDef(raw["wrap"], true)
	case "barcode":
		sym := strOf(raw["symbology"])
		if !validSymbologies[sym] {
			sym = "code128"
		}
		base["symbology"] = sym
		base["content"] = truncStr(raw["content"], 1000)
		base["humanReadable"] = toBoolDef(raw["humanReadable"], true)
	case "qr":
		ecc := strOf(raw["ecc"])
		if ecc != "L" && ecc != "M" && ecc != "Q" && ecc != "H" {
			ecc = "M"
		}
		base["content"] = truncStr(raw["content"], 2000)
		base["ecc"] = ecc
	case "line":
		ls := strOf(raw["lineStyle"])
		if ls != "solid" && ls != "dashed" && ls != "dotted" && ls != "dashdot" {
			ls = "solid"
		}
		base["strokeWidth"] = numClamp(raw["strokeWidth"], 0.4, 0.05, 20)
		base["lineStyle"] = ls
		base["dashLength"] = numClamp(raw["dashLength"], 1.5, 0.1, 100)
		base["gapLength"] = numClamp(raw["gapLength"], 1.0, 0.1, 100)
	case "rect":
		base["strokeWidth"] = numClamp(raw["strokeWidth"], 0.4, 0.05, 20)
		base["fill"] = toBoolDef(raw["fill"], false)
	case "image":
		src := truncStr(raw["src"], 300)
		if !imageSrcRe.MatchString(src) {
			src = ""
		}
		fit := strOf(raw["fit"])
		if fit != "contain" && fit != "cover" && fit != "fill" {
			fit = "contain"
		}
		base["src"] = src
		base["fit"] = fit
		base["threshold"] = math.Round(numClamp(raw["threshold"], 128, 0, 255))
		base["dither"] = toBoolDef(raw["dither"], true)
		base["invert"] = toBoolDef(raw["invert"], false)
	}
	return base
}

func ensureGeo(obj map[string]any) map[string]any {
	return map[string]any{
		"x":        toFloat(obj["x"]),
		"y":        toFloat(obj["y"]),
		"w":        mathMax(0, toFloat(obj["w"])),
		"h":        mathMax(0, toFloat(obj["h"])),
		"rotation": normDeg(toFloat(obj["rotation"])),
	}
}

func mergeGeo(obj map[string]any) map[string]any {
	out := make(map[string]any, len(obj)+5)
	for k, v := range obj {
		out[k] = v
	}
	g := ensureGeo(obj)
	for k, v := range g {
		out[k] = v
	}
	return out
}
