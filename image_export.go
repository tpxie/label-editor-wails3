package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strings"

	"github.com/fogleman/gg"
	"golang.org/x/image/font"
)

const maxExportDim = 4096.0

type ExportImageMetrics struct {
	DPI      float64
	PxPerMm  float64
	WidthPx  int
	HeightPx int
}

type ExportImageResult struct {
	Buffer []byte
	Width  int
	Height int
	DPI    float64
}

func computeExportMetrics(page map[string]any, scale any) ExportImageMetrics {
	baseDpi := toFloatDef(page["dpi"], 203)
	if baseDpi < 100 {
		baseDpi = 100
	}
	if baseDpi > 1200 {
		baseDpi = 1200
	}
	s := 2.0
	if f, ok := numericValue(scale); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && f > 0 {
		s = f
	}
	if s < 1 {
		s = 1
	}
	if s > 4 {
		s = 4
	}
	dpi := baseDpi * s
	widthMm := mathMax(1, toFloatDef(page["widthMm"], 60))
	heightMm := mathMax(1, toFloatDef(page["heightMm"], 40))
	maxMm := mathMax(widthMm, heightMm)
	if dpi*maxMm/25.4 > maxExportDim {
		dpi = maxExportDim * 25.4 / maxMm
	}
	pxPerMm := dpi / 25.4
	w := int(math.Floor(widthMm*pxPerMm + 0.5))
	h := int(math.Floor(heightMm*pxPerMm + 0.5))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return ExportImageMetrics{DPI: dpi, PxPerMm: pxPerMm, WidthPx: w, HeightPx: h}
}

func withExportObjectTransform(ctx *gg.Context, obj map[string]any, pxPerMm float64, fn func(wPx, hPx float64)) {
	x := toFloat(obj["x"])
	y := toFloat(obj["y"])
	w := mathMax(0, toFloat(obj["w"]))
	h := mathMax(0, toFloat(obj["h"]))
	rot := normDeg(toFloat(obj["rotation"]))
	cx := (x + w/2) * pxPerMm
	cy := (y + h/2) * pxPerMm
	wPx := w * pxPerMm
	hPx := h * pxPerMm
	ctx.Push()
	ctx.Translate(cx, cy)
	ctx.Rotate(rot * math.Pi / 180)
	ctx.Translate(-wPx/2, -hPx/2)
	fn(wPx, hPx)
	ctx.Pop()
}

func drawExportText(ctx *gg.Context, obj map[string]any, pxPerMm float64) error {
	text := strOf(obj["content"])
	if text == "" {
		return nil
	}
	fontPx := mathMax(1, toFloatDef(obj["fontSize"], 3)*pxPerMm)
	face, err := labelFace(strOf(obj["fontWeight"]), fontPx)
	if err != nil {
		return err
	}
	withExportObjectTransform(ctx, obj, pxPerMm, func(wPx, hPx float64) {
		if wPx < 0.5 || hPx < 0.5 {
			return
		}
		// 先绘制到与对象框同尺寸的透明图层，天然实现框内裁剪，
		// 避免使用 gg.Clip（其遮罩在 Pop 后不会恢复，会泄漏到后续对象）。
		lw := int(math.Ceil(wPx))
		lh := int(math.Ceil(hPx))
		if lw < 1 {
			lw = 1
		}
		if lh < 1 {
			lh = 1
		}
		layout := layoutText(TextLayoutOptions{
			Text:       text,
			BoxW:       wPx,
			BoxH:       hPx,
			FontSize:   fontPx,
			LineHeight: toFloatDef(obj["lineHeight"], 1.25),
			Align:      strOf(obj["align"]),
			Valign:     strOf(obj["valign"]),
			Wrap:       toBoolDef(obj["wrap"], true),
		}, func(s string) float64 { return measureText(face, s) })
		layer := image.NewRGBA(image.Rect(0, 0, lw, lh))
		src := image.NewUniform(color.Black)
		for _, line := range layout.Lines {
			if line.Text == "" {
				continue
			}
			d := &font.Drawer{
				Dst:  layer,
				Src:  src,
				Face: face,
				Dot:  fixedPoint(line.X, line.Baseline),
			}
			d.DrawString(line.Text)
		}
		ctx.Push()
		ctx.Scale(wPx/float64(lw), hPx/float64(lh))
		ctx.DrawImage(layer, 0, 0)
		ctx.Pop()
	})
	return nil
}

func drawExportBarcode(ctx *gg.Context, obj map[string]any, pxPerMm, dpi float64) error {
	text := strOf(obj["content"])
	isQR := strOf(obj["type"]) == "qr"
	label := "条码"
	if isQR {
		label = "二维码"
	}
	if text == "" {
		return fmt.Errorf("%s内容为空，无法导出图片", label)
	}
	img, _, err := renderBarcodeBase(obj, text, dpi)
	if err != nil {
		return fmt.Errorf("%s内容无效：%s", label, friendlyBarcodeError(err))
	}
	bw := float64(img.Bounds().Dx())
	bh := float64(img.Bounds().Dy())
	withExportObjectTransform(ctx, obj, pxPerMm, func(wPx, hPx float64) {
		if wPx < 0.5 || hPx < 0.5 {
			return
		}
		ctx.Push()
		if bw > 0 && bh > 0 {
			ctx.Scale(wPx/bw, hPx/bh)
			ctx.DrawImage(img, 0, 0)
		}
		ctx.Pop()
	})
	return nil
}

func drawExportRect(ctx *gg.Context, obj map[string]any, pxPerMm float64) {
	withExportObjectTransform(ctx, obj, pxPerMm, func(wPx, hPx float64) {
		if wPx <= 0 || hPx <= 0 {
			return
		}
		ctx.Push()
		ctx.SetRGB(0, 0, 0)
		if toBoolDef(obj["fill"], false) {
			ctx.DrawRectangle(0, 0, wPx, hPx)
			ctx.Fill()
		} else {
			lw := mathMax(1, toFloatDef(obj["strokeWidth"], 0.3)*pxPerMm)
			ctx.SetLineWidth(lw)
			ctx.DrawRectangle(lw/2, lw/2, mathMax(0, wPx-lw), mathMax(0, hPx-lw))
			ctx.Stroke()
		}
		ctx.Pop()
	})
}

func drawExportLine(ctx *gg.Context, obj map[string]any, pxPerMm float64) {
	withExportObjectTransform(ctx, obj, pxPerMm, func(wPx, hPx float64) {
		lw := mathMax(1, toFloatDef(obj["strokeWidth"], 0.3)*pxPerMm)
		ctx.Push()
		ctx.SetRGB(0, 0, 0)
		ctx.SetLineWidth(lw)
		if dash := getLineDash(obj); dash != nil {
			if dash.Cap == "round" {
				ctx.SetLineCap(gg.LineCapRound)
			} else {
				ctx.SetLineCap(gg.LineCapButt)
			}
			ds := make([]float64, len(dash.Dashes))
			for i, d := range dash.Dashes {
				ds[i] = mathMax(0.01, d*pxPerMm)
			}
			ctx.SetDash(ds...)
		} else {
			ctx.SetLineCap(gg.LineCapButt)
		}
		ctx.MoveTo(0, 0)
		ctx.LineTo(wPx, hPx)
		ctx.Stroke()
		ctx.Pop()
	})
}

func bitsToOpaqueRGBA(bits []byte, w, h, rowBytes int) *image.RGBA {
	if rowBytes < 1 {
		rowBytes = (w + 7) / 8
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := out.PixOffset(x, y)
			on := (bits[y*rowBytes+(x>>3)]>>uint(7-(x&7)))&1 == 1
			if on {
				out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 255
			} else {
				out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 255, 255, 255, 255
			}
		}
	}
	return out
}

func drawExportImageObject(ctx *gg.Context, cfg *Config, obj map[string]any, pxPerMm, dpi float64) error {
	base, _, err := loadImageCanvas(cfg, obj, dpi)
	if err != nil {
		return err
	}
	w := base.Bounds().Dx()
	h := base.Bounds().Dy()
	gray := rgbaToGray(base.Pix, w, h)
	threshold := 128.0
	if v, ok := numericValue(obj["threshold"]); ok {
		threshold = v
	}
	packed := grayToBits(gray, w, h, threshold, toBoolDef(obj["dither"], true), toBoolDef(obj["invert"], false))
	processed := bitsToOpaqueRGBA(packed.Bits, w, h, packed.RowBytes)
	withExportObjectTransform(ctx, obj, pxPerMm, func(wPx, hPx float64) {
		if wPx < 0.5 || hPx < 0.5 {
			return
		}
		ctx.Push()
		if w > 0 && h > 0 {
			ctx.Scale(wPx/float64(w), hPx/float64(h))
			ctx.DrawImage(processed, 0, 0)
		}
		ctx.Pop()
	})
	return nil
}

var exportTypeLabels = map[string]string{
	"text": "文本", "barcode": "条码", "qr": "二维码", "rect": "矩形", "line": "直线", "image": "图片",
}

// generateLabelImage 将一张已解析占位符的标签渲染为 PNG（白底黑字，效果与编辑器预览 / 热敏打印一致）
func generateLabelImage(cfg *Config, page map[string]any, objects []map[string]any, scale any) (ExportImageResult, error) {
	metrics := computeExportMetrics(page, scale)
	ctx := gg.NewContext(metrics.WidthPx, metrics.HeightPx)
	ctx.SetRGB(1, 1, 1)
	ctx.DrawRectangle(0, 0, float64(metrics.WidthPx), float64(metrics.HeightPx))
	ctx.Fill()

	for _, raw := range objects {
		obj := map[string]any{}
		for k, v := range raw {
			obj[k] = v
		}
		obj["x"] = toFloat(raw["x"])
		obj["y"] = toFloat(raw["y"])
		obj["w"] = mathMax(0, toFloat(raw["w"]))
		obj["h"] = mathMax(0, toFloat(raw["h"]))
		obj["rotation"] = normDeg(toFloat(raw["rotation"]))

		typ := strOf(obj["type"])
		var err error
		switch typ {
		case "text":
			err = drawExportText(ctx, obj, metrics.PxPerMm)
		case "barcode", "qr":
			err = drawExportBarcode(ctx, obj, metrics.PxPerMm, metrics.DPI)
		case "rect":
			drawExportRect(ctx, obj, metrics.PxPerMm)
		case "line":
			drawExportLine(ctx, obj, metrics.PxPerMm)
		case "image":
			err = drawExportImageObject(ctx, cfg, obj, metrics.PxPerMm, metrics.DPI)
		}
		if err != nil {
			label := exportTypeLabels[typ]
			if label == "" {
				label = typ
			}
			return ExportImageResult{}, fmt.Errorf("%s对象处理失败：%v", label, err)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, ctx.Image()); err != nil {
		return ExportImageResult{}, err
	}
	return ExportImageResult{Buffer: buf.Bytes(), Width: metrics.WidthPx, Height: metrics.HeightPx, DPI: metrics.DPI}, nil
}

var filenameIllegalRe = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)
var filenameTrailingRe = regexp.MustCompile(`[. ]+$`)

// sanitizeFilename 与 shared/templateJson.js 的 sanitizeFilename 保持一致
func sanitizeFilename(name string) string {
	s := strings.TrimSpace(name)
	s = filenameIllegalRe.ReplaceAllString(s, "_")
	s = filenameTrailingRe.ReplaceAllString(s, "")
	if s == "" {
		s = "未命名模板"
	}
	runes := []rune(s)
	if len(runes) > 80 {
		s = strings.TrimSpace(string(runes[:80]))
	}
	if s == "" {
		s = "未命名模板"
	}
	return s
}
