package main

import (
	"regexp"
	"strings"
)

type TextLayoutLine struct {
	Text     string
	X        float64
	YTop     float64
	Width    float64
	Baseline float64
}

type TextLayoutResult struct {
	Lines        []TextLayoutLine
	LineHeight   float64
	TotalHeight  float64
	OffsetY      float64
	FontSize     float64
	OverflowY    bool
	MaxLineWidth float64
}

type TextLayoutOptions struct {
	Text       string
	BoxW       float64
	BoxH       float64
	FontSize   float64
	LineHeight float64
	Align      string
	Valign     string
	Wrap       bool
}

const baselineShift = 0.36

var textTokenRe = regexp.MustCompile(`[\x{2E80}-\x{9FFF}\x{F900}-\x{FAFF}\x{FF00}-\x{FFEF}\x{3000}-\x{303F}]|[^\t\n\v\f\r \x{00A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}\x{2E80}-\x{9FFF}\x{F900}-\x{FAFF}\x{FF00}-\x{FFEF}\x{3000}-\x{303F}]+|[\t\n\v\f\r \x{00A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}]+`)

func tokenizeText(paragraph string) []string {
	return textTokenRe.FindAllString(paragraph, -1)
}

func splitLongToken(token string, boxW float64, measure func(string) float64) []string {
	var parts []string
	cur := ""
	runes := []rune(token)
	for _, r := range runes {
		next := cur + string(r)
		if cur != "" && measure(next) > boxW {
			parts = append(parts, cur)
			cur = string(r)
		} else {
			cur = next
		}
	}
	if cur != "" {
		parts = append(parts, cur)
	}
	return parts
}

func layoutText(opts TextLayoutOptions, measure func(string) float64) TextLayoutResult {
	text := strings.ReplaceAll(strOf(opts.Text), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\t", "    ")
	boxW := mathMax(0, opts.BoxW)
	boxH := mathMax(0, opts.BoxH)
	fontSize := mathMax(0.1, opts.FontSize)
	lineHeightMul := opts.LineHeight
	if lineHeightMul <= 0 {
		lineHeightMul = 1.25
	}
	if lineHeightMul < 0.5 {
		lineHeightMul = 0.5
	}
	align := opts.Align
	if align == "" {
		align = "left"
	}
	valign := opts.Valign
	if valign == "" {
		valign = "top"
	}
	wrap := opts.Wrap
	lineH := fontSize * lineHeightMul

	paragraphs := strings.Split(text, "\n")
	var lines []string
	for _, para := range paragraphs {
		if !wrap || boxW <= 0 {
			lines = append(lines, para)
			continue
		}
		if para == "" {
			lines = append(lines, "")
			continue
		}
		tokens := tokenizeText(para)
		cur := ""
		for _, tok := range tokens {
			candidate := cur + tok
			if measure(candidate) <= boxW+1e-6 {
				cur = candidate
				continue
			}
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			if measure(tok) <= boxW+1e-6 {
				cur = tok
			} else {
				parts := splitLongToken(tok, boxW, measure)
				for i, part := range parts {
					if i < len(parts)-1 {
						lines = append(lines, part)
					} else {
						cur = part
					}
				}
			}
		}
		lines = append(lines, cur)
	}

	totalHeight := float64(len(lines)) * lineH
	offsetY := 0.0
	if totalHeight < boxH {
		if valign == "middle" {
			offsetY = (boxH - totalHeight) / 2
		} else if valign == "bottom" {
			offsetY = boxH - totalHeight
		}
	}
	out := make([]TextLayoutLine, 0, len(lines))
	maxW := 0.0
	for j, line := range lines {
		w := measure(line)
		x := 0.0
		if align == "center" {
			x = (boxW - w) / 2
		} else if align == "right" {
			x = boxW - w
		}
		yTop := offsetY + float64(j)*lineH
		out = append(out, TextLayoutLine{
			Text:     line,
			X:        x,
			YTop:     yTop,
			Width:    w,
			Baseline: yTop + lineH/2 + fontSize*baselineShift,
		})
		if w > maxW {
			maxW = w
		}
	}
	return TextLayoutResult{
		Lines:        out,
		LineHeight:   lineH,
		TotalHeight:  totalHeight,
		OffsetY:      offsetY,
		FontSize:     fontSize,
		OverflowY:    totalHeight > boxH+0.5,
		MaxLineWidth: maxW,
	}
}
