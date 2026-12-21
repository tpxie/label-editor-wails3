package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"

	"github.com/fogleman/gg"
	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

type aabbDotsInfo struct {
	X, Y, W, H int
}

func jsRound(x float64) float64 {
	return math.Floor(x + 0.5)
}

func textFontPx(obj map[string]any, dpi float64) float64 {
	return mathMax(1, toFloatDef(obj["fontSize"], 3)*dpi/25.4)
}

func dotsBoxOf(obj map[string]any, dpi float64) (int, int) {
	w := mmToDots(toFloat(obj["w"]), dpi)
	h := mmToDots(toFloat(obj["h"]), dpi)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

func aabbDots(obj map[string]any, dpi float64) aabbDotsInfo {
	b := getAABB(ensureGeo(obj))
	x := jsRound(b.X * dpi / 25.4)
	y := jsRound(b.Y * dpi / 25.4)
	w := mmToDots(b.W, dpi)
	h := mmToDots(b.H, dpi)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return aabbDotsInfo{X: int(x), Y: int(y), W: w, H: h}
}

func fixedPoint(x, y float64) fixed.Point26_6 {
	return fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.Int26_6(math.Round(y * 64))}
}

func rotateRGBA(src *image.RGBA, deg float64) *image.RGBA {
	d := int(normDeg(deg)) % 360
	if d == 0 {
		return src
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if d == 90 || d == 270 {
		dst := image.NewRGBA(image.Rect(0, 0, sh, sw))
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				sp := src.PixOffset(x, y)
				var nx, ny int
				if d == 90 {
					nx = sh - 1 - y
					ny = x
				} else {
					nx = y
					ny = sw - 1 - x
				}
				dp := dst.PixOffset(nx, ny)
				copy(dst.Pix[dp:dp+4], src.Pix[sp:sp+4])
			}
		}
		return dst
	}
	// 180
	dst := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			sp := src.PixOffset(x, y)
			dp := dst.PixOffset(sw-1-x, sh-1-y)
			copy(dst.Pix[dp:dp+4], src.Pix[sp:sp+4])
		}
	}
	return dst
}

func alphaOfRGBA(img *image.RGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	alpha := make([]byte, w*h)
	for i, p := 0, 3; i < len(alpha); i, p = i+1, p+4 {
		alpha[i] = img.Pix[p]
	}
	return alpha
}

func layoutForFace(obj map[string]any, text string, boxW, boxH, dpi float64) (TextLayoutResult, font.Face, float64, error) {
	fontPx := textFontPx(obj, dpi)
	weight := strOf(obj["fontWeight"])
	face, err := labelFace(weight, fontPx)
	if err != nil {
		return TextLayoutResult{}, nil, fontPx, err
	}
	lineH := toFloatDef(obj["lineHeight"], 1.25)
	layout := layoutText(TextLayoutOptions{
		Text:       text,
		BoxW:       boxW,
		BoxH:       boxH,
		FontSize:   fontPx,
		LineHeight: lineH,
		Align:      strOf(obj["align"]),
		Valign:     strOf(obj["valign"]),
		Wrap:       toBoolDef(obj["wrap"], true),
	}, func(s string) float64 { return measureText(face, s) })
	return layout, face, fontPx, nil
}

// renderTextBitmap 文本 → 1bit 位图
func renderTextBitmap(obj map[string]any, text string, dpi float64) (Bitmap, error) {
	g := ensureGeo(obj)
	boxW, boxH := dotsBoxOf(g, dpi)
	layout, face, _, err := layoutForFace(obj, text, float64(boxW), float64(boxH), dpi)
	if err != nil {
		return Bitmap{}, err
	}
	base := image.NewRGBA(image.Rect(0, 0, boxW, boxH))
	src := image.NewUniform(color.Black)
	for _, line := range layout.Lines {
		if line.Text == "" {
			continue
		}
		d := &font.Drawer{
			Dst:  base,
			Src:  src,
			Face: face,
			Dot:  fixedPoint(line.X, line.Baseline),
		}
		d.DrawString(line.Text)
	}
	rotated := rotateRGBA(base, toFloat(g["rotation"]))
	alpha := alphaOfRGBA(rotated)
	packed := alphaToBits(alpha, rotated.Bounds().Dx(), rotated.Bounds().Dy(), 96)
	a := aabbDots(g, dpi)
	packed.X, packed.Y = a.X, a.Y
	return packed, nil
}

// renderBarcodeBitmap 条码/二维码 → 1bit 位图
func renderBarcodeBitmap(obj map[string]any, text string, dpi float64) (Bitmap, error) {
	base, g, err := renderBarcodeBase(obj, text, dpi)
	if err != nil {
		return Bitmap{}, err
	}
	rotated := rotateRGBA(base, toFloat(g["rotation"]))
	alpha := alphaOfRGBA(rotated)
	packed := alphaToBits(alpha, rotated.Bounds().Dx(), rotated.Bounds().Dy(), 96)
	a := aabbDots(g, dpi)
	packed.X, packed.Y = a.X, a.Y
	return packed, nil
}

// renderLineBitmap 线条 → 位图（带线宽外扩 padding）
func renderLineBitmap(obj map[string]any, dpi float64) Bitmap {
	g := ensureGeo(obj)
	boxW, boxH := dotsBoxOf(g, dpi)
	strokeDots := mathMax(1, math.Round(toFloatDef(obj["strokeWidth"], 0.3)*dpi/25.4))
	pad := int(math.Ceil(strokeDots/2)) + 1
	a := aabbDots(g, dpi)
	cw := a.W + pad*2
	ch := a.H + pad*2
	if cw < 1 {
		cw = 1
	}
	if ch < 1 {
		ch = 1
	}
	dc := gg.NewContext(cw, ch)
	dc.SetColor(color.Black)
	dc.Translate(float64(cw)/2, float64(ch)/2)
	dc.Rotate(toFloat(g["rotation"]) * math.Pi / 180)
	dc.SetLineWidth(strokeDots)
	if dash := getLineDash(obj); dash != nil {
		if dash.Cap == "round" {
			dc.SetLineCap(gg.LineCapRound)
		} else {
			dc.SetLineCap(gg.LineCapButt)
		}
		ds := make([]float64, len(dash.Dashes))
		for i, d := range dash.Dashes {
			ds[i] = mathMax(0.05, d*dpi/25.4)
		}
		dc.SetDash(ds...)
	} else {
		dc.SetLineCap(gg.LineCapButt)
	}
	dc.DrawLine(-float64(boxW)/2, -float64(boxH)/2, float64(boxW)/2, float64(boxH)/2)
	dc.Stroke()
	img, ok := dc.Image().(*image.RGBA)
	if !ok {
		return Bitmap{}
	}
	alpha := alphaOfRGBA(img)
	packed := alphaToBits(alpha, cw, ch, 80)
	packed.X = a.X - pad
	packed.Y = a.Y - pad
	return packed
}

func resolveUploadFile(cfg *Config, src string) (string, error) {
	name := filepath.Base(strOf(src))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "", nil
	}
	full := filepath.Join(cfg.UploadDir, name)
	if _, err := os.Stat(full); err != nil {
		return "", nil
	}
	return full, nil
}

func decodeImageFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// loadImageCanvas 图片 → 未旋转画布（透明背景，已按 fit 绘制）
func loadImageCanvas(cfg *Config, obj map[string]any, dpi float64) (*image.RGBA, map[string]any, error) {
	g := ensureGeo(obj)
	boxW, boxH := dotsBoxOf(g, dpi)
	src := strOf(obj["src"])
	file, err := resolveUploadFile(cfg, src)
	if err != nil {
		return nil, nil, err
	}
	if file == "" {
		return nil, nil, fmt.Errorf("图片文件不存在：%s", src)
	}
	img, err := decodeImageFile(file)
	if err != nil {
		return nil, nil, fmt.Errorf("图片解码失败：%w", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, boxW, boxH))
	sw := float64(img.Bounds().Dx())
	sh := float64(img.Bounds().Dy())
	r := fitRect(sw, sh, float64(boxW), float64(boxH), strOf(obj["fit"]))
	if r.SW > 0 && r.SH > 0 && r.DW > 0 && r.DH > 0 {
		// 源图裁剪区域
		sx0 := int(math.Round(r.SX))
		sy0 := int(math.Round(r.SY))
		sx1 := int(math.Round(r.SX + r.SW))
		sy1 := int(math.Round(r.SY + r.SH))
		if sx0 < 0 {
			sx0 = 0
		}
		if sy0 < 0 {
			sy0 = 0
		}
		if sx1 > img.Bounds().Dx() {
			sx1 = img.Bounds().Dx()
		}
		if sy1 > img.Bounds().Dy() {
			sy1 = img.Bounds().Dy()
		}
		srcRect := image.Rect(sx0, sy0, sx1, sy1).Add(img.Bounds().Min)
		dx0 := int(math.Round(r.DX))
		dy0 := int(math.Round(r.DY))
		dx1 := int(math.Round(r.DX + r.DW))
		dy1 := int(math.Round(r.DY + r.DH))
		if dx1 > boxW {
			dx1 = boxW
		}
		if dy1 > boxH {
			dy1 = boxH
		}
		if dx0 < 0 {
			dx0 = 0
		}
		if dy0 < 0 {
			dy0 = 0
		}
		if dx1 > dx0 && dy1 > dy0 && srcRect.Dx() > 0 && srcRect.Dy() > 0 {
			xdraw.CatmullRom.Scale(canvas, image.Rect(dx0, dy0, dx1, dy1), img, srcRect, xdraw.Over, nil)
		}
	}
	return canvas, g, nil
}

// renderImageBitmap 图片 → 1bit 抖动位图
func renderImageBitmap(cfg *Config, obj map[string]any, dpi float64) (Bitmap, error) {
	base, g, err := loadImageCanvas(cfg, obj, dpi)
	if err != nil {
		return Bitmap{}, err
	}
	rotated := rotateRGBA(base, toFloat(g["rotation"]))
	w, h := rotated.Bounds().Dx(), rotated.Bounds().Dy()
	gray := rgbaToGray(rotated.Pix, w, h)
	threshold := 128.0
	if v, ok := numericValue(obj["threshold"]); ok {
		threshold = v
	}
	packed := grayToBits(gray, w, h, threshold, toBoolDef(obj["dither"], true), toBoolDef(obj["invert"], false))
	a := aabbDots(g, dpi)
	packed.X, packed.Y = a.X, a.Y
	return packed, nil
}

// renderImageCanvasRGBA 用于 PDF 导出：未旋转图片画布
func renderImageCanvasRGBA(cfg *Config, obj map[string]any, dpi float64) (*image.RGBA, map[string]any, error) {
	return loadImageCanvas(cfg, obj, dpi)
}
