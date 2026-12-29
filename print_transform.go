package main

import (
	"math"
	"strconv"
	"strings"
)

// printRotations 整张标签打印/导出允许的顺时针旋转角度。
var printRotations = []int{0, 90, 180, 270}

// normalizePrintRotation 校验并规范化「整张标签打印旋转」角度（顺时针，0/90/180/270）。
func normalizePrintRotation(value any) (int, error) {
	if value == nil {
		return 0, nil
	}
	if s, ok := value.(string); ok && strings.TrimSpace(s) == "" {
		return 0, nil
	}
	f, ok := numericValue(value)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, httpErr(400, "整张标签旋转角度必须为 0 / 90 / 180 / 270 之一")
	}
	deg := int(math.Mod(math.Mod(f, 360)+360, 360))
	for _, allowed := range printRotations {
		if deg == allowed {
			return deg, nil
		}
	}
	return 0, httpErr(400, "整张标签旋转角度必须为 0 / 90 / 180 / 270 之一")
}

// rotateDoc 生成整张标签旋转后的文档副本（不修改原模板，仅用于本次打印/导出）。
// 顺时针旋转：坐标系随页面一起旋转；90°/270° 会交换页面宽高。
// 所有对象的中心按同一变换旋转，对象自身 rotation 同步累加。
func rotateDoc(doc Doc, rotation any) (Doc, error) {
	deg, err := normalizePrintRotation(rotation)
	if err != nil {
		return Doc{}, err
	}
	if deg == 0 {
		return doc, nil
	}
	W := toFloat(doc.Page["widthMm"])
	H := toFloat(doc.Page["heightMm"])
	swap := deg == 90 || deg == 270
	page := make(map[string]any, len(doc.Page)+2)
	for k, v := range doc.Page {
		page[k] = v
	}
	if swap {
		page["widthMm"] = H
		page["heightMm"] = W
	} else {
		page["widthMm"] = W
		page["heightMm"] = H
	}
	objects := make([]map[string]any, 0, len(doc.Objects))
	for _, raw := range doc.Objects {
		obj := make(map[string]any, len(raw)+3)
		for k, v := range raw {
			obj[k] = v
		}
		w := math.Max(0, toFloat(obj["w"]))
		h := math.Max(0, toFloat(obj["h"]))
		cx := toFloat(obj["x"]) + w/2
		cy := toFloat(obj["y"]) + h/2
		var nx, ny float64
		switch deg {
		case 90:
			nx = H - cy
			ny = cx
		case 180:
			nx = W - cx
			ny = H - cy
		default:
			nx = cy
			ny = W - cx
		}
		obj["x"] = round3(nx - w/2)
		obj["y"] = round3(ny - h/2)
		obj["rotation"] = normDeg(toFloat(obj["rotation"]) + float64(deg))
		objects = append(objects, obj)
	}
	return Doc{Page: page, Objects: objects}, nil
}

func round3(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1000) / 1000
}

func rotationLabel(rotation int) string {
	if rotation == 0 {
		return ""
	}
	return "整张旋转 " + strconv.Itoa(rotation) + "°"
}
