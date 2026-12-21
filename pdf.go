package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/go-pdf/fpdf"
)

const pdfK = 72.0 / 25.4 // mm → pt
const pdfBarcodeDPI = 600.0
const pdfImageDPI = 300.0

type pdfCtx struct {
	cfg        *Config
	f          *fpdf.Fpdf
	pageH      float64
	imgCounter int
	imgNames   map[string]string
}

func toBlackWhiteRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := src.PixOffset(x, y)
			a := float64(src.Pix[i+3]) / 255.0
			r := float64(src.Pix[i])*a + 255*(1-a)
			g := float64(src.Pix[i+1])*a + 255*(1-a)
			b := float64(src.Pix[i+2])*a + 255*(1-a)
			lum := 0.299*r + 0.587*g + 0.114*b
			o := out.PixOffset(x, y)
			if lum < 128 {
				out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = 0, 0, 0, 255
			} else {
				out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = white.R, white.G, white.B, 255
			}
		}
	}
	return out
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *pdfCtx) registerPNG(name string, pngBytes []byte) error {
	p.f.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(pngBytes))
	return p.f.Error()
}

func drawImageInLocalBoxPDF(p *pdfCtx, name string, g map[string]any, rectX, rectY, rectW, rectH float64) {
	if rectW <= 0 || rectH <= 0 {
		return
	}
	rot := normDeg(toFloat(g["rotation"]))
	cx := toFloat(g["x"]) + toFloat(g["w"])/2
	cy := toFloat(g["y"]) + toFloat(g["h"])/2
	if rot != 0 {
		p.f.TransformBegin()
		p.f.TransformRotate(-rot, cx, cy)
	}
	p.f.ImageOptions(name, toFloat(g["x"])+rectX, toFloat(g["y"])+rectY, rectW, rectH, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
	if rot != 0 {
		p.f.TransformEnd()
	}
}

func drawTextObjectPDF(p *pdfCtx, rawObj map[string]any, text string) error {
	if text == "" {
		return nil
	}
	g := ensureGeo(rawObj)
	fontSizeMM := mathMax(0.1, toFloatDef(g["fontSize"], 3))
	style := ""
	if strOf(g["fontWeight"]) == "bold" {
		style = "B"
	}
	fontSizePt := fontSizeMM * pdfK
	p.f.SetFont("LabelSans", style, fontSizePt)
	if err := p.f.Error(); err != nil {
		return err
	}
	boxW := mathMax(0, toFloat(g["w"]))
	boxH := mathMax(0, toFloat(g["h"]))
	layout := layoutText(TextLayoutOptions{
		Text:       text,
		BoxW:       boxW,
		BoxH:       boxH,
		FontSize:   fontSizeMM,
		LineHeight: toFloatDef(g["lineHeight"], 1.25),
		Align:      strOf(g["align"]),
		Valign:     strOf(g["valign"]),
		Wrap:       toBoolDef(g["wrap"], true),
	}, func(s string) float64 { return p.f.GetStringWidth(s) })
	rot := normDeg(toFloat(g["rotation"]))
	for _, line := range layout.Lines {
		if line.Text == "" || line.YTop > boxH+0.2 {
			continue
		}
		pt := localToDoc(g, line.X, line.Baseline)
		if rot != 0 {
			p.f.TransformBegin()
			p.f.TransformRotate(-rot, pt.X, pt.Y)
			p.f.Text(pt.X, pt.Y, line.Text)
			p.f.TransformEnd()
		} else {
			p.f.Text(pt.X, pt.Y, line.Text)
		}
	}
	return p.f.Error()
}

func drawBarcodePDF(p *pdfCtx, obj map[string]any, text string) error {
	if text == "" {
		return fmt.Errorf("条码内容为空")
	}
	key := strings.Join([]string{
		strOf(obj["type"]), strOf(obj["symbology"]), strOf(obj["ecc"]),
		fmt.Sprintf("%v", toBoolDef(obj["humanReadable"], true)),
		fmt.Sprintf("%.4f", toFloat(obj["w"])), fmt.Sprintf("%.4f", toFloat(obj["h"])), text,
	}, "\x00")
	name, ok := p.imgNames[key]
	if !ok {
		img, _, err := renderBarcodeBase(obj, text, pdfBarcodeDPI)
		if err != nil {
			return err
		}
		// 透明背景改为白底，兼容所有 PDF 查看器
		white := image.NewRGBA(img.Bounds())
		for i := 0; i < len(white.Pix); i += 4 {
			white.Pix[i], white.Pix[i+1], white.Pix[i+2], white.Pix[i+3] = 255, 255, 255, 255
		}
		compositeOver(white, img)
		pngBytes, err := encodePNG(white)
		if err != nil {
			return err
		}
		p.imgCounter++
		name = fmt.Sprintf("bc%d", p.imgCounter)
		if err := p.registerPNG(name, pngBytes); err != nil {
			return err
		}
		p.imgNames[key] = name
	}
	drawImageInLocalBoxPDF(p, name, obj, 0, 0, toFloat(obj["w"]), toFloat(obj["h"]))
	return p.f.Error()
}

func compositeOver(dst *image.RGBA, src *image.RGBA) {
	b := src.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			si := src.PixOffset(x, y)
			a := int(src.Pix[si+3])
			if a == 0 {
				continue
			}
			di := dst.PixOffset(x, y)
			if a == 255 {
				copy(dst.Pix[di:di+4], src.Pix[si:si+4])
				continue
			}
			for c := 0; c < 3; c++ {
				dst.Pix[di+c] = uint8((int(src.Pix[si+c])*a + int(dst.Pix[di+c])*(255-a)) / 255)
			}
			dst.Pix[di+3] = 255
		}
	}
}

func drawImageObjectPDF(p *pdfCtx, obj map[string]any) error {
	base, _, err := renderImageCanvasRGBA(p.cfg, obj, pdfImageDPI)
	if err != nil {
		return err
	}
	// 白底合成透明区域
	white := image.NewRGBA(base.Bounds())
	for i := 0; i < len(white.Pix); i += 4 {
		white.Pix[i], white.Pix[i+1], white.Pix[i+2], white.Pix[i+3] = 255, 255, 255, 255
	}
	// 保留透明像素（fit=contain 的留白应为白色而非黑）
	for y := base.Bounds().Min.Y; y < base.Bounds().Max.Y; y++ {
		for x := base.Bounds().Min.X; x < base.Bounds().Max.X; x++ {
			si := base.PixOffset(x, y)
			di := white.PixOffset(x, y)
			a := int(base.Pix[si+3])
			if a == 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				white.Pix[di+c] = uint8((int(base.Pix[si+c])*a + 255*(255-a)) / 255)
			}
		}
	}
	pngBytes, err := encodePNG(white)
	if err != nil {
		return err
	}
	p.imgCounter++
	name := fmt.Sprintf("im%d", p.imgCounter)
	if err := p.registerPNG(name, pngBytes); err != nil {
		return err
	}
	drawImageInLocalBoxPDF(p, name, obj, 0, 0, toFloat(obj["w"]), toFloat(obj["h"]))
	return p.f.Error()
}

func drawRectObjectPDF(p *pdfCtx, obj map[string]any) error {
	g := ensureGeo(obj)
	aabb := getAABB(g)
	w := mathMax(0.1, aabb.W)
	h := mathMax(0.1, aabb.H)
	p.f.SetFillColor(0, 0, 0)
	p.f.SetDrawColor(0, 0, 0)
	if toBoolDef(g["fill"], false) {
		p.f.Rect(aabb.X, aabb.Y, w, h, "F")
	} else {
		sw := toFloatDef(g["strokeWidth"], 0.3)
		lw := mathMax(0.2/pdfK, sw)
		p.f.SetLineWidth(lw)
		p.f.Rect(aabb.X, aabb.Y, w, h, "D")
	}
	return p.f.Error()
}

func drawLineObjectPDF(p *pdfCtx, obj map[string]any) error {
	g := ensureGeo(obj)
	a, b := lineEndpoints(g)
	sw := toFloatDef(g["strokeWidth"], 0.3)
	lw := mathMax(0.2/pdfK, sw)
	p.f.SetLineWidth(lw)
	p.f.SetDrawColor(0, 0, 0)
	if dash := getLineDash(g); dash != nil {
		ds := make([]float64, len(dash.Dashes))
		for i, d := range dash.Dashes {
			ds[i] = mathMax(0.01, d)
		}
		p.f.SetDashPattern(ds, 0)
		if dash.Cap == "round" {
			p.f.SetLineCapStyle("round")
		} else {
			p.f.SetLineCapStyle("butt")
		}
	} else {
		p.f.SetDashPattern([]float64{}, 0)
		p.f.SetLineCapStyle("butt")
	}
	p.f.Line(a.X, a.Y, b.X, b.Y)
	p.f.SetDashPattern([]float64{}, 0)
	p.f.SetLineCapStyle("butt")
	return p.f.Error()
}

func generatePdf(cfg *Config, doc *Doc, labels [][]map[string]any, title string) ([]byte, error) {
	pageW := mathMax(1, toFloatDef(doc.Page["widthMm"], 60))
	pageH := mathMax(1, toFloatDef(doc.Page["heightMm"], 40))

	f := fpdf.New("P", "mm", "A4", "")
	f.SetMargins(0, 0, 0)
	f.SetAutoPageBreak(false, 0)
	f.SetCompression(true)
	f.SetCreator("Label Editor", true)
	f.SetProducer("Label Editor (Go fpdf)", true)
	if title != "" {
		f.SetTitle(title, true)
	}
	if err := decodeEmbeddedFonts(); err != nil {
		return nil, err
	}
	f.AddUTF8FontFromBytes("LabelSans", "", fontRegularBytes)
	f.AddUTF8FontFromBytes("LabelSans", "B", fontBoldBytes)
	if err := f.Error(); err != nil {
		return nil, fmt.Errorf("嵌入中文字体失败：%w", err)
	}
	f.SetTextColor(0, 0, 0)
	f.SetDrawColor(0, 0, 0)
	f.SetFillColor(0, 0, 0)

	p := &pdfCtx{cfg: cfg, f: f, pageH: pageH, imgNames: map[string]string{}}
	for _, objects := range labels {
		f.AddPageFormat("P", fpdf.SizeType{Wd: pageW, Ht: pageH})
		for _, rawObj := range objects {
			obj := mergeGeo(rawObj)
			typ := strOf(obj["type"])
			var err error
			switch typ {
			case "text":
				err = drawTextObjectPDF(p, obj, strOf(obj["content"]))
			case "barcode", "qr":
				err = drawBarcodePDF(p, obj, strOf(obj["content"]))
			case "rect":
				err = drawRectObjectPDF(p, obj)
			case "line":
				err = drawLineObjectPDF(p, obj)
			case "image":
				err = drawImageObjectPDF(p, obj)
			}
			if err != nil {
				label := TypeLabels[typ]
				if label == "" {
					label = typ
				}
				return nil, fmt.Errorf("%s对象处理失败：%v", label, err)
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
