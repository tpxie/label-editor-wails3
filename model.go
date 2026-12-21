package main

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"
)

type Symbology struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Bwip  string `json:"bwip"`
	Tspl  string `json:"tspl"`
	Hint  string `json:"hint"`
}

var Symbologies = []Symbology{
	{Value: "code128", Label: "Code 128", Bwip: "code128", Tspl: "128", Hint: "任意 ASCII 字符"},
	{Value: "code39", Label: "Code 39", Bwip: "code39", Tspl: "39", Hint: "数字、大写字母及 - . 空格 $ / + %"},
	{Value: "code93", Label: "Code 93", Bwip: "code93", Tspl: "93", Hint: "数字、大写字母及部分符号"},
	{Value: "ean13", Label: "EAN-13", Bwip: "ean13", Tspl: "EAN13", Hint: "12 或 13 位数字"},
	{Value: "ean8", Label: "EAN-8", Bwip: "ean8", Tspl: "EAN8", Hint: "7 或 8 位数字"},
	{Value: "upca", Label: "UPC-A", Bwip: "upca", Tspl: "UPCA", Hint: "11 或 12 位数字"},
	{Value: "upce", Label: "UPC-E", Bwip: "upce", Tspl: "UPCE", Hint: "7 或 8 位数字"},
	{Value: "interleaved2of5", Label: "ITF（交叉 25 码）", Bwip: "interleaved2of5", Tspl: "ITF", Hint: "偶数位数字"},
	{Value: "itf14", Label: "ITF-14", Bwip: "itf14", Tspl: "ITF14", Hint: "13 或 14 位数字"},
	{Value: "rationalizedCodabar", Label: "Codabar", Bwip: "rationalizedCodabar", Tspl: "CODABAR", Hint: "数字及 - $ : / . +，通常以 A-D 开头结尾"},
}

var validSymbologies = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range Symbologies {
		m[s.Value] = true
	}
	return m
}()

func findSymbology(value string) Symbology {
	for _, s := range Symbologies {
		if s.Value == value {
			return s
		}
	}
	return Symbologies[0]
}

var TypeLabels = map[string]string{
	"text":    "文本",
	"barcode": "一维码",
	"qr":      "二维码",
	"line":    "直线",
	"rect":    "矩形",
	"image":   "图片",
}

type DefaultSettings struct {
	PrinterName   string `json:"printerName"`
	Density       int    `json:"density"`
	Speed         int    `json:"speed"`
	DefaultDPI    int    `json:"defaultDpi"`
	DefaultCopies int    `json:"defaultCopies"`
	TextMode      string `json:"textMode"`
	SequenceStart int    `json:"sequenceStart"`
}

var DefaultSettingsValues = DefaultSettings{
	PrinterName:   "",
	Density:       8,
	Speed:         4,
	DefaultDPI:    203,
	DefaultCopies: 1,
	TextMode:      "hybrid",
	SequenceStart: 1,
}

type BuiltinFont struct {
	Name string
	W    int
	H    int
}

var TSPLBuiltinFonts = []BuiltinFont{
	{Name: "1", W: 8, H: 12},
	{Name: "2", W: 12, H: 20},
	{Name: "3", W: 16, H: 24},
	{Name: "4", W: 24, H: 32},
	{Name: "5", W: 32, H: 48},
}

func newID(prefix string) string {
	if prefix == "" {
		prefix = "o"
	}
	const chars = "0123456789abcdefghijklmnopqrstuvwxyz"
	var b strings.Builder
	for i := 0; i < 8; i++ {
		b.WriteByte(chars[rand.Intn(len(chars))])
	}
	return fmt.Sprintf("%s_%s%s", prefix, time.Now().Format("20060102150405"), b.String())
}

func jsNumberString(n float64) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return "0"
	}
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return fmt.Sprintf("%d", int64(n))
	}
	return fmt.Sprintf("%v", n)
}
