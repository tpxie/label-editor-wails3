package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var placeholderRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
var dateTokenRe = regexp.MustCompile(`yyyy|yy|MM|M|dd|d|HH|H|mm|m|ss|s|SSS`)

type PlaceholderToken struct {
	Kind          string
	Name          string
	Start         float64
	Step          float64
	ExplicitStart bool
	Format        string
}

type PlaceholderContext struct {
	Data           map[string]any
	SeqIndex       int
	Now            time.Time
	SequenceStart  *float64
	KeepUnresolved bool
}

func padNum(n int, width int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	for len(s) < width {
		s = "0" + s
	}
	if neg {
		return "-" + s
	}
	return s
}

func formatDateTime(t time.Time, pattern string) string {
	m := map[string]string{
		"yyyy": strconv.Itoa(t.Year()),
		"yy":   padNum(t.Year()%100, 2),
		"MM":   padNum(int(t.Month()), 2),
		"M":    strconv.Itoa(int(t.Month())),
		"dd":   padNum(t.Day(), 2),
		"d":    strconv.Itoa(t.Day()),
		"HH":   padNum(t.Hour(), 2),
		"H":    strconv.Itoa(t.Hour()),
		"mm":   padNum(t.Minute(), 2),
		"m":    strconv.Itoa(t.Minute()),
		"ss":   padNum(t.Second(), 2),
		"s":    strconv.Itoa(t.Second()),
		"SSS":  padNum(t.Nanosecond()/1e6, 3),
	}
	return dateTokenRe.ReplaceAllStringFunc(pattern, func(tok string) string {
		if v, ok := m[tok]; ok {
			return v
		}
		return tok
	})
}

func parsePlaceholderToken(inner string) PlaceholderToken {
	s := strings.TrimSpace(inner)
	if !strings.HasPrefix(s, "@") {
		return PlaceholderToken{Kind: "field", Name: s}
	}
	parts := strings.Split(s[1:], ":")
	keyword := strings.ToLower(strings.TrimSpace(parts[0]))
	restParts := parts[1:]
	rest := strings.Join(restParts, ":")
	switch keyword {
	case "seq":
		start := 1.0
		step := 1.0
		explicit := false
		if len(restParts) > 0 && strings.TrimSpace(restParts[0]) != "" {
			if sv, err := strconv.ParseFloat(strings.TrimSpace(restParts[0]), 64); err == nil {
				start = sv
				explicit = true
			}
		}
		if len(restParts) > 1 && strings.TrimSpace(restParts[1]) != "" {
			if tv, err := strconv.ParseFloat(strings.TrimSpace(restParts[1]), 64); err == nil && tv != 0 {
				step = tv
			}
		}
		return PlaceholderToken{Kind: "seq", Start: start, Step: step, ExplicitStart: explicit}
	case "date":
		if rest == "" {
			rest = "yyyy-MM-dd"
		}
		return PlaceholderToken{Kind: "date", Format: rest}
	case "time":
		if rest == "" {
			rest = "HH:mm:ss"
		}
		return PlaceholderToken{Kind: "time", Format: rest}
	case "datetime", "now":
		if rest == "" {
			rest = "yyyy-MM-dd HH:mm:ss"
		}
		return PlaceholderToken{Kind: "datetime", Format: rest}
	default:
		return PlaceholderToken{Kind: "field", Name: s}
	}
}

func resolvePlaceholders(str string, ctx PlaceholderContext) string {
	if ctx.Now.IsZero() {
		ctx.Now = time.Now()
	}
	return placeholderRe.ReplaceAllStringFunc(str, func(match string) string {
		sub := placeholderRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		token := parsePlaceholderToken(sub[1])
		switch token.Kind {
		case "seq":
			start := token.Start
			if !token.ExplicitStart && ctx.SequenceStart != nil {
				start = *ctx.SequenceStart
			}
			return jsNumberString(start + token.Step*float64(ctx.SeqIndex))
		case "date", "time", "datetime":
			return formatDateTime(ctx.Now, token.Format)
		default:
			if ctx.Data != nil {
				if v, ok := ctx.Data[token.Name]; ok {
					if v == nil {
						return ""
					}
					return strOf(v)
				}
			}
			if ctx.KeepUnresolved {
				return match
			}
			return ""
		}
	})
}

func placeholderFieldsOf(str string) []string {
	var out []string
	matches := placeholderRe.FindAllStringSubmatch(str, -1)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		tok := parsePlaceholderToken(m[1])
		if tok.Kind != "field" {
			continue
		}
		found := false
		for _, f := range out {
			if f == tok.Name {
				found = true
				break
			}
		}
		if !found {
			out = append(out, tok.Name)
		}
	}
	return out
}
