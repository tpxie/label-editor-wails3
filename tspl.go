package main

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var wideRatioSymbologies = map[string]bool{
	"code39":              true,
	"code93":              true,
	"rationalizedCodabar": true,
	"interleaved2of5":     true,
	"itf14":               true,
}

func fmtMm(n float64) string {
	v := math.Round(toFloat(n)*1000) / 1000
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func isAsciiPrintable(s string, allowNewlines bool) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= 0x20 && b <= 0x7E {
			continue
		}
		if allowNewlines && (b == '\r' || b == '\n') {
			continue
		}
		return false
	}
	return true
}

type nativeFontPick struct {
	Name   string
	W, H   int
	Mul    int
	Height int
	Diff   float64
	Score  float64
}

func pickNativeFont(targetPx float64) nativeFontPick {
	var best nativeFontPick
	has := false
	for _, f := range TSPLBuiltinFonts {
		for mul := 1; mul <= 10; mul++ {
			h := f.H * mul
			diff := math.Abs(float64(h) - targetPx)
			score := diff*1000 + float64(mul)*10 - float64(f.H)*0.01
			if !has || score < best.Score {
				has = true
				best = nativeFontPick{Name: f.Name, W: f.W, H: f.H, Mul: mul, Height: h, Diff: diff, Score: score}
			}
		}
	}
	return best
}

type serverTextLayout struct {
	Layout TextLayoutResult
	FontPx float64
	WDots  int
	HDots  int
}

func layoutTextServer(obj map[string]any, content string, dpi float64) (serverTextLayout, error) {
	wDots := mmToDots(toFloat(obj["w"]), dpi)
	hDots := mmToDots(toFloat(obj["h"]), dpi)
	if wDots < 1 {
		wDots = 1
	}
	if hDots < 1 {
		hDots = 1
	}
	fontPx := textFontPx(obj, dpi)
	face, err := labelFace(strOf(obj["fontWeight"]), fontPx)
	if err != nil {
		return serverTextLayout{}, err
	}
	layout := layoutText(TextLayoutOptions{
		Text:       content,
		BoxW:       float64(wDots),
		BoxH:       float64(hDots),
		FontSize:   fontPx,
		LineHeight: toFloatDef(obj["lineHeight"], 1.25),
		Align:      strOf(obj["align"]),
		Valign:     strOf(obj["valign"]),
		Wrap:       toBoolDef(obj["wrap"], true),
	}, func(s string) float64 { return measureText(face, s) })
	return serverTextLayout{Layout: layout, FontPx: fontPx, WDots: wDots, HDots: hDots}, nil
}

func canNativeText(obj map[string]any, content string, settings Settings) bool {
	if settings.TextMode == "bitmap" {
		return false
	}
	if normDeg(toFloat(obj["rotation"])) != 0 {
		return false
	}
	if content == "" {
		return false
	}
	if strings.ContainsAny(content, "\"\\") {
		return false
	}
	return isAsciiPrintable(content, true)
}

func canNativeBarcode(obj map[string]any, content string) bool {
	if normDeg(toFloat(obj["rotation"])) != 0 {
		return false
	}
	if content == "" {
		return false
	}
	if strings.ContainsAny(content, "\"\\\r\n") {
		return false
	}
	return isAsciiPrintable(content, false)
}

func cropBitmap(bmp Bitmap, boundsW, boundsH int, hasBounds bool) *Bitmap {
	bx, by := bmp.X, bmp.Y
	if !hasBounds {
		return &Bitmap{Bits: bmp.Bits, RowBytes: bmp.RowBytes, Width: bmp.Width, Height: bmp.Height, X: bx, Y: by}
	}
	x0 := maxInt(0, bx)
	y0 := maxInt(0, by)
	x1 := minInt(boundsW, bx+bmp.Width)
	y1 := minInt(boundsH, by+bmp.Height)
	if x1 <= x0 || y1 <= y0 {
		return nil
	}
	sx := x0 - bx
	sy := y0 - by
	w := x1 - x0
	h := y1 - y0
	if sx == 0 && sy == 0 && w == bmp.Width && h == bmp.Height {
		return &Bitmap{Bits: bmp.Bits, RowBytes: bmp.RowBytes, Width: w, Height: h, X: x0, Y: y0}
	}
	rowBytes := (w + 7) / 8
	bits := make([]byte, rowBytes*h)
	for y := 0; y < h; y++ {
		srcRow := (sy + y) * bmp.RowBytes
		dstRow := y * rowBytes
		for x := 0; x < w; x++ {
			srcX := sx + x
			if int((bmp.Bits[srcRow+(srcX>>3)]>>uint(7-(srcX&7)))&1) == 1 {
				bits[dstRow+(x>>3)] |= byte(0x80 >> uint(x&7))
			}
		}
	}
	return &Bitmap{Bits: bits, RowBytes: rowBytes, Width: w, Height: h, X: x0, Y: y0}
}

func emitBitmap(chunks *bytes.Buffer, bmp Bitmap, boundsW, boundsH int, hasBounds bool) {
	clipped := cropBitmap(bmp, boundsW, boundsH, hasBounds)
	if clipped == nil {
		return
	}
	out := make([]byte, len(clipped.Bits))
	for i, b := range clipped.Bits {
		out[i] = ^b
	}
	fmt.Fprintf(chunks, "BITMAP %d,%d,%d,%d,0,", clipped.X, clipped.Y, clipped.RowBytes, clipped.Height)
	chunks.Write(out)
	chunks.WriteString("\r\n")
}

func emitNativeText(chunks *bytes.Buffer, obj map[string]any, dpi float64, info serverTextLayout) {
	x0 := mmToDots(toFloat(obj["x"]), dpi)
	y0 := mmToDots(toFloat(obj["y"]), dpi)
	wDots := mmToDots(toFloat(obj["w"]), dpi)
	layout := info.Layout
	pf := pickNativeFont(info.FontPx)
	align := strOf(obj["align"])
	alignCode := 1
	anchorX := x0
	if align == "center" {
		alignCode = 2
		anchorX = x0 + int(math.Round(float64(wDots)/2))
	} else if align == "right" {
		alignCode = 3
		anchorX = x0 + wDots
	}
	if anchorX < 0 {
		anchorX = 0
	}
	for _, line := range layout.Lines {
		if line.Text == "" {
			continue
		}
		y := int(math.Max(0, math.Round(float64(y0)+line.YTop+layout.LineHeight/2-float64(pf.Height)/2)))
		fmt.Fprintf(chunks, "TEXT %d,%d,\"%s\",0,%d,%d,%d,\"%s\"\r\n", anchorX, y, pf.Name, pf.Mul, pf.Mul, alignCode, line.Text)
	}
}

func emitText(chunks *bytes.Buffer, obj map[string]any, content string, dpi float64, settings Settings, boundsW, boundsH int) error {
	if content == "" {
		return nil
	}
	if canNativeText(obj, content, settings) {
		info, err := layoutTextServer(obj, content, dpi)
		if err != nil {
			return err
		}
		customSpacing := false
		for _, line := range info.Layout.Lines {
			if line.Text != "" && customSpacingRe.MatchString(line.Text) {
				customSpacing = true
				break
			}
		}
		if !customSpacing {
			emitNativeText(chunks, obj, dpi, info)
			return nil
		}
	}
	bmp, err := renderTextBitmap(obj, content, dpi)
	if err != nil {
		return err
	}
	emitBitmap(chunks, bmp, boundsW, boundsH, true)
	return nil
}

var customSpacingRe = regexp.MustCompile(`^\s|\s$|\s\s+`)

type barcodeError struct{ msg string }

func (e *barcodeError) Error() string { return e.msg }

func wrapBarcodeError(typeName string, err error) error {
	if err == nil {
		return nil
	}
	msg := friendlyBarcodeError(err)
	return &barcodeError{msg: typeName + "内容无效：" + msg}
}

func emitBarcodeLike(chunks *bytes.Buffer, doc *Doc, cfg *Config, obj map[string]any, content string, dpi float64, settings Settings, boundsW, boundsH int) error {
	typ := strOf(obj["type"])
	typeName := "一维码"
	if typ == "qr" {
		typeName = "二维码"
	} else {
		sym := findSymbology(strOf(obj["symbology"]))
		typeName = sym.Label + " 条码"
	}
	if content == "" {
		return errors.New("条码内容为空，无法打印（请检查数据绑定或条码内容）")
	}
	if canNativeBarcode(obj, content) {
		modules, err := measureBarcodeModules(obj, content)
		if err != nil {
			return wrapBarcodeError(typeName, err)
		}
		x0 := mmToDots(toFloat(obj["x"]), dpi)
		y0 := mmToDots(toFloat(obj["y"]), dpi)
		wDots := mmToDots(toFloat(obj["w"]), dpi)
		hDots := mmToDots(toFloat(obj["h"]), dpi)
		if typ == "qr" {
			minSide := minInt(wDots, hDots)
			cell := minInt(10, minSide/modules)
			if cell >= 1 {
				size := modules * cell
				qx := maxInt(0, x0+int(math.Floor(float64(wDots-size)/2)))
				qy := maxInt(0, y0+int(math.Floor(float64(hDots-size)/2)))
				ecc := strOf(obj["ecc"])
				if ecc != "L" && ecc != "M" && ecc != "Q" && ecc != "H" {
					ecc = "M"
				}
				fmt.Fprintf(chunks, "QRCODE %d,%d,%s,%d,A,0,\"%s\"\r\n", qx, qy, ecc, cell, content)
				return nil
			}
		} else {
			sym := findSymbology(strOf(obj["symbology"]))
			narrow := minInt(10, wDots/modules)
			if narrow >= 1 {
				wide := narrow
				if wideRatioSymbologies[strOf(obj["symbology"])] {
					wide = minInt(10, narrow*2)
				}
				totalW := narrow * modules
				bx := maxInt(0, x0+int(math.Floor(float64(wDots-totalW)/2)))
				human := toBoolDef(obj["humanReadable"], true)
				reserve := 0
				if human {
					reserve = maxInt(10, int(math.Round(float64(hDots)*0.22)))
				}
				barH := maxInt(4, hDots-reserve)
				humanFlag := 0
				if human {
					humanFlag = 1
				}
				fmt.Fprintf(chunks, "BARCODE %d,%d,\"%s\",%d,%d,0,%d,%d,\"%s\"\r\n", bx, y0, sym.Tspl, barH, humanFlag, narrow, wide, content)
				return nil
			}
		}
	}
	bmp, err := renderBarcodeBitmap(obj, content, dpi)
	if err != nil {
		return wrapBarcodeError(typeName, err)
	}
	emitBitmap(chunks, bmp, boundsW, boundsH, true)
	return nil
}

func emitRect(chunks *bytes.Buffer, obj map[string]any, dpi float64) {
	aabb := getAABB(ensureGeo(obj))
	x := int(jsRound(aabb.X * dpi / 25.4))
	y := int(jsRound(aabb.Y * dpi / 25.4))
	w := mmToDots(aabb.W, dpi)
	h := mmToDots(aabb.H, dpi)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if toBoolDef(obj["fill"], false) {
		fmt.Fprintf(chunks, "BAR %d,%d,%d,%d\r\n", x, y, w, h)
	} else {
		thick := maxInt(1, int(math.Round(toFloatDef(obj["strokeWidth"], 0.3)*dpi/25.4)))
		fmt.Fprintf(chunks, "BOX %d,%d,%d,%d,%d\r\n", x, y, x+w-1, y+h-1, thick)
	}
}

func emitLine(chunks *bytes.Buffer, obj map[string]any, dpi float64, boundsW, boundsH int) {
	g := ensureGeo(obj)
	if normalizeLineStyle(strOf(obj["lineStyle"])) != "solid" {
		bmp := renderLineBitmap(obj, dpi)
		emitBitmap(chunks, bmp, boundsW, boundsH, true)
		return
	}
	a, b := lineEndpoints(g)
	ax, ay := a.X*dpi/25.4, a.Y*dpi/25.4
	bx, by := b.X*dpi/25.4, b.Y*dpi/25.4
	thick := maxInt(1, int(math.Round(toFloatDef(obj["strokeWidth"], 0.3)*dpi/25.4)))
	dx := math.Abs(bx - ax)
	dy := math.Abs(by - ay)
	if dy <= 0.75 {
		x := int(math.Round(math.Min(ax, bx)))
		y := int(math.Round((ay+by)/2 - float64(thick)/2))
		w := maxInt(1, int(math.Round(dx)))
		fmt.Fprintf(chunks, "BAR %d,%d,%d,%d\r\n", x, maxInt(0, y), w, thick)
		return
	}
	if dx <= 0.75 {
		x := int(math.Round((ax+bx)/2 - float64(thick)/2))
		y := int(math.Round(math.Min(ay, by)))
		h := maxInt(1, int(math.Round(dy)))
		fmt.Fprintf(chunks, "BAR %d,%d,%d,%d\r\n", maxInt(0, x), y, thick, h)
		return
	}
	bmp := renderLineBitmap(obj, dpi)
	emitBitmap(chunks, bmp, boundsW, boundsH, true)
}

func emitImage(chunks *bytes.Buffer, cfg *Config, obj map[string]any, dpi float64, boundsW, boundsH int) error {
	bmp, err := renderImageBitmap(cfg, obj, dpi)
	if err != nil {
		return fmt.Errorf("图片处理失败：%w", err)
	}
	emitBitmap(chunks, bmp, boundsW, boundsH, true)
	return nil
}

func objectLabel(obj map[string]any) string {
	typ := strOf(obj["type"])
	if l, ok := TypeLabels[typ]; ok {
		return l
	}
	return typ
}

// generateTspl 生成整份 TSPL 任务
func generateTspl(cfg *Config, doc *Doc, labels [][]map[string]any, settings Settings) ([]byte, error) {
	dpi := toFloatDef(doc.Page["dpi"], 203)
	if dpi == 0 {
		dpi = 203
	}
	pageW := toFloatDef(doc.Page["widthMm"], 60)
	pageH := toFloatDef(doc.Page["heightMm"], 40)
	pageGap := toFloatDef(doc.Page["gapMm"], 0)
	boundsW := mmToDots(pageW, dpi)
	boundsH := mmToDots(pageH, dpi)

	var chunks bytes.Buffer
	line := func(s string) { chunks.WriteString(s); chunks.WriteString("\r\n") }
	line(fmt.Sprintf("SIZE %s mm,%s mm", fmtMm(pageW), fmtMm(pageH)))
	line(fmt.Sprintf("GAP %s mm,0 mm", fmtMm(pageGap)))
	line("DIRECTION 1")
	line("REFERENCE 0,0")
	line(fmt.Sprintf("DENSITY %d", settings.Density))
	line(fmt.Sprintf("SPEED %d", settings.Speed))

	for _, objects := range labels {
		line("CLS")
		for _, rawObj := range objects {
			obj := mergeGeo(rawObj)
			typ := strOf(obj["type"])
			content := strOf(obj["content"])
			var err error
			switch typ {
			case "text":
				err = emitText(&chunks, obj, content, dpi, settings, boundsW, boundsH)
			case "barcode", "qr":
				err = emitBarcodeLike(&chunks, doc, cfg, obj, content, dpi, settings, boundsW, boundsH)
			case "rect":
				emitRect(&chunks, obj, dpi)
			case "line":
				emitLine(&chunks, obj, dpi, boundsW, boundsH)
			case "image":
				err = emitImage(&chunks, cfg, obj, dpi, boundsW, boundsH)
			}
			if err != nil {
				title := objectLabel(obj)
				snippet := ""
				if _, ok := rawObj["content"]; ok {
					r := []rune(content)
					if len(r) > 30 {
						r = r[:30]
					}
					snippet = "「" + string(r) + "」"
				}
				return nil, fmt.Errorf("%s%s 处理失败：%v", title, snippet, err)
			}
		}
		line("PRINT 1,1")
	}
	return chunks.Bytes(), nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
