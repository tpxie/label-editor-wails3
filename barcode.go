package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strings"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/codabar"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/code39"
	"github.com/boombuler/barcode/code93"
	"github.com/boombuler/barcode/ean"
	"github.com/boombuler/barcode/qr"
	"github.com/boombuler/barcode/twooffive"
	"golang.org/x/image/font"
)

type EncodedBarcode struct {
	Modules []bool // 一维码：模块序列（true=黑）；二维码：n*n 矩阵，索引 y*n+x
	N       int
	IsQR    bool
	Display string
}

var digitsRe = regexp.MustCompile(`^[0-9]+$`)

func encodeBarcode(obj map[string]any, text string) (EncodedBarcode, error) {
	if text == "" {
		return EncodedBarcode{}, errors.New("条码内容为空")
	}
	if strOf(obj["type"]) == "qr" {
		level := qr.M
		switch strings.ToUpper(strOf(obj["ecc"])) {
		case "L":
			level = qr.L
		case "Q":
			level = qr.Q
		case "H":
			level = qr.H
		}
		bc, err := qr.Encode(text, level, qr.Auto)
		if err != nil {
			return EncodedBarcode{}, err
		}
		b := bc.Bounds()
		n := b.Dx()
		if b.Dy() < n {
			n = b.Dy()
		}
		if n < 1 {
			return EncodedBarcode{}, errors.New("二维码生成失败")
		}
		mods := make([]bool, n*n)
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				g := color.GrayModel.Convert(bc.At(x, y)).(color.Gray)
				mods[y*n+x] = g.Y < 128
			}
		}
		return EncodedBarcode{Modules: mods, N: n, IsQR: true, Display: text}, nil
	}

	sym := strOf(obj["symbology"])
	if sym == "" {
		sym = "code128"
	}
	var bc barcode.Barcode
	var display string
	var err error
	switch sym {
	case "code128":
		bc, err = code128.Encode(text)
		display = text
	case "code39":
		bc, err = code39.Encode(text, false, false)
		display = text
	case "code93":
		bc, err = code93.Encode(text, false, false)
		display = text
	case "ean13":
		if !digitsRe.MatchString(text) || (len(text) != 12 && len(text) != 13) {
			err = errors.New("EAN-13 需要 12 或 13 位数字")
		} else {
			bc, err = ean.Encode(text)
			if bc != nil {
				display = bc.Content()
			}
		}
	case "ean8":
		if !digitsRe.MatchString(text) || (len(text) != 7 && len(text) != 8) {
			err = errors.New("EAN-8 需要 7 或 8 位数字")
		} else {
			bc, err = ean.Encode(text)
			if bc != nil {
				display = bc.Content()
			}
		}
	case "upca":
		if !digitsRe.MatchString(text) || (len(text) != 11 && len(text) != 12) {
			err = errors.New("UPC-A 需要 11 或 12 位数字")
		} else {
			bc, err = ean.Encode("0" + text)
			if bc != nil {
				c := bc.Content()
				if len(c) == 13 && c[0] == '0' {
					display = c[1:]
				} else {
					display = c
				}
			}
		}
	case "upce":
		var bits []bool
		bits, display, err = encodeUPCE(text)
		if err == nil {
			return EncodedBarcode{Modules: bits, N: len(bits), IsQR: false, Display: display}, nil
		}
	case "interleaved2of5":
		if !digitsRe.MatchString(text) || len(text)%2 != 0 {
			err = errors.New("ITF（交叉 25 码）需要偶数位数字")
		} else {
			bc, err = twooffive.Encode(text, true)
			display = text
		}
	case "itf14":
		if !digitsRe.MatchString(text) || (len(text) != 13 && len(text) != 14) {
			err = errors.New("ITF-14 需要 13 或 14 位数字")
		} else {
			code := text
			if len(code) == 13 {
				code, err = twooffive.AddCheckSum(code)
			} else {
				withCheck, e2 := twooffive.AddCheckSum(code[:13])
				if e2 != nil {
					err = e2
				} else if withCheck != code {
					err = errors.New("ITF-14 校验位不正确")
				}
			}
			if err == nil {
				bc, err = twooffive.Encode(code, true)
				display = code
			}
		}
	case "rationalizedCodabar":
		bc, err = codabar.Encode(text)
		display = text
	default:
		err = fmt.Errorf("不支持的条码类型：%s", sym)
	}
	if err != nil {
		return EncodedBarcode{}, err
	}
	if bc == nil {
		return EncodedBarcode{}, errors.New("条码生成失败")
	}
	n := bc.Bounds().Dx()
	if n < 1 {
		return EncodedBarcode{}, errors.New("条码宽度无效")
	}
	mods := make([]bool, n)
	for x := 0; x < n; x++ {
		g := color.GrayModel.Convert(bc.At(x, 0)).(color.Gray)
		mods[x] = g.Y < 128
	}
	return EncodedBarcode{Modules: mods, N: n, IsQR: false, Display: display}, nil
}

func upcCheckDigit(body11 string) byte {
	sum := 0
	for i := 0; i < 11; i++ {
		d := int(body11[i] - '0')
		if i%2 == 0 {
			sum += 3 * d
		} else {
			sum += d
		}
	}
	return byte('0' + (10-sum%10)%10)
}

func expandUPCE(ns byte, payload string) (string, error) {
	if len(payload) != 6 {
		return "", errors.New("UPC-E 数据长度无效")
	}
	if ns != '0' && ns != '1' {
		return "", errors.New("UPC-E 仅支持数字系统 0 或 1")
	}
	d := payload
	var body string
	switch d[5] {
	case '0', '1', '2':
		body = string(ns) + d[0:2] + string(d[5]) + "0000" + d[2:5]
	case '3':
		body = string(ns) + d[0:3] + "00000" + d[3:5]
	case '4':
		body = string(ns) + d[0:4] + "00000" + d[4:5]
	default:
		body = string(ns) + d[0:5] + "0000" + d[5:6]
	}
	if len(body) != 11 {
		return "", errors.New("UPC-E 展开失败")
	}
	check := upcCheckDigit(body)
	full := body + string(check)
	if full[0] != ns {
		return "", errors.New("UPC-E 展开失败")
	}
	return full[1:], nil
}

var upceParity = [10]string{
	"EEEOOO", "EEOEOO", "EEOOEO", "EEOOOE", "EOEEOO",
	"EOOEEO", "EOOOEE", "EOEOEO", "EOEOOE", "EOOEOE",
}

var upceLeftOdd = [10][7]bool{
	{false, false, false, true, true, false, true},
	{false, false, true, true, false, false, true},
	{false, false, true, false, false, true, true},
	{false, true, true, true, true, false, true},
	{false, true, false, false, false, true, true},
	{false, true, true, false, false, false, true},
	{false, true, false, true, true, true, true},
	{false, true, true, true, false, true, true},
	{false, true, true, false, true, true, true},
	{false, false, false, true, false, true, true},
}

var upceLeftEven = [10][7]bool{
	{false, true, false, false, true, true, true},
	{false, true, true, false, false, true, true},
	{false, false, true, true, false, true, true},
	{false, true, false, false, false, false, true},
	{false, false, true, true, true, false, true},
	{false, true, true, true, false, false, true},
	{false, false, false, false, true, false, true},
	{false, false, true, false, false, false, true},
	{false, false, false, true, false, false, true},
	{false, false, true, false, true, true, true},
}

func encodeUPCE(text string) ([]bool, string, error) {
	if !digitsRe.MatchString(text) || (len(text) != 6 && len(text) != 7 && len(text) != 8) {
		return nil, "", errors.New("UPC-E 需要 6、7 或 8 位数字")
	}
	var ns byte = '0'
	var payload string
	var check byte
	switch len(text) {
	case 6:
		payload = text
	case 7:
		ns = text[0]
		payload = text[1:7]
	case 8:
		ns = text[0]
		payload = text[1:7]
		check = text[7]
	}
	if ns != '0' && ns != '1' {
		return nil, "", errors.New("UPC-E 仅支持数字系统 0 或 1")
	}
	upca, err := expandUPCE(ns, payload)
	if err != nil {
		return nil, "", err
	}
	if len(text) == 8 && check != upca[len(upca)-1] {
		return nil, "", errors.New("UPC-E 校验位不正确")
	}
	check = upca[len(upca)-1]
	pattern := upceParity[int(check-'0')]
	if ns == '1' {
		b := []byte(pattern)
		for i := range b {
			if b[i] == 'E' {
				b[i] = 'O'
			} else {
				b[i] = 'E'
			}
		}
		pattern = string(b)
	}
	bits := []bool{true, false, true}
	for i := 0; i < 6; i++ {
		d := int(payload[i] - '0')
		var seg [7]bool
		if pattern[i] == 'E' {
			seg = upceLeftEven[d]
		} else {
			seg = upceLeftOdd[d]
		}
		bits = append(bits, seg[:]...)
	}
	bits = append(bits, false, true, false, true, false, true)
	display := string(ns) + payload + string(check)
	if len(text) == 6 {
		display = payload + string(check)
	}
	return bits, display, nil
}

func friendlyBarcodeError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func measureBarcodeModules(obj map[string]any, text string) (int, error) {
	enc, err := encodeBarcode(obj, text)
	if err != nil {
		return 0, err
	}
	if enc.N < 1 {
		return 1, nil
	}
	return enc.N, nil
}

// renderBarcodeBase 返回未旋转的条码画布（透明背景 + 黑色图形）
func renderBarcodeBase(obj map[string]any, text string, dpi float64) (*image.RGBA, map[string]any, error) {
	enc, err := encodeBarcode(obj, text)
	if err != nil {
		return nil, nil, err
	}
	g := ensureGeo(obj)
	boxW := mmToDots(toFloat(g["w"]), dpi)
	boxH := mmToDots(toFloat(g["h"]), dpi)
	if boxW < 1 {
		boxW = 1
	}
	if boxH < 1 {
		boxH = 1
	}
	img := image.NewRGBA(image.Rect(0, 0, boxW, boxH))
	black := color.RGBA{0, 0, 0, 255}

	if enc.IsQR {
		n := enc.N
		side := mathMin(float64(boxW), float64(boxH))
		if side < 1 {
			side = 1
		}
		ox := (float64(boxW) - side) / 2
		oy := (float64(boxH) - side) / 2
		for y := 0; y < boxH; y++ {
			fy := float64(y) + 0.5 - oy
			if fy < 0 || fy >= side {
				continue
			}
			my := int(fy * float64(n) / side)
			if my < 0 || my >= n {
				continue
			}
			for x := 0; x < boxW; x++ {
				fx := float64(x) + 0.5 - ox
				if fx < 0 || fx >= side {
					continue
				}
				mx := int(fx * float64(n) / side)
				if mx >= 0 && mx < n && enc.Modules[my*n+mx] {
					img.SetRGBA(x, y, black)
				}
			}
		}
		return img, g, nil
	}

	human := toBoolDef(obj["humanReadable"], true)
	reserve := 0
	if human {
		reserve = int(math.Round(float64(boxH) * 0.22))
		if reserve < 1 {
			reserve = 1
		}
	}
	barH := boxH - reserve
	if barH < 1 {
		barH = 1
	}
	n := enc.N
	for y := 0; y < barH; y++ {
		for x := 0; x < boxW; x++ {
			mi := int(float64(x) * float64(n) / float64(boxW))
			if mi < 0 || mi >= n {
				mi = n - 1
			}
			if enc.Modules[mi] {
				img.SetRGBA(x, y, black)
			}
		}
	}
	if human && reserve > 0 && enc.Display != "" {
		px := float64(reserve) * 0.78
		if px < 4 {
			px = 4
		}
		face, err := labelFace("normal", px)
		if err == nil {
			w := measureText(face, enc.Display)
			maxW := float64(boxW) * 0.96
			if w > maxW && w > 0 {
				px = px * maxW / w
				if px < 3 {
					px = 3
				}
				if f2, e2 := labelFace("normal", px); e2 == nil {
					face = f2
					w = measureText(face, enc.Display)
				}
			}
			x := (float64(boxW) - w) / 2
			if x < 0 {
				x = 0
			}
			baseline := float64(barH) + float64(reserve)*0.78
			d := &font.Drawer{
				Dst:  img,
				Src:  image.NewUniform(color.Black),
				Face: face,
				Dot:  fixedPoint(x, baseline),
			}
			d.DrawString(enc.Display)
		}
	}
	return img, g, nil
}

func barcodePNG(obj map[string]any, text string, dpi float64) ([]byte, error) {
	img, _, err := renderBarcodeBase(obj, text, dpi)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
