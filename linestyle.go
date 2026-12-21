package main

type LineDash struct {
	Dashes []float64
	Cap    string
}

func normalizeLineStyle(v string) string {
	if v == "dashed" || v == "dotted" || v == "dashdot" {
		return v
	}
	return "solid"
}

func getLineDash(obj map[string]any) *LineDash {
	style := normalizeLineStyle(strOf(obj["lineStyle"]))
	if style == "solid" {
		return nil
	}
	sw := toFloat(obj["strokeWidth"])
	if sw <= 0 {
		sw = 0.3
	}
	if sw < 0.05 {
		sw = 0.05
	}
	dash := toFloatOr(obj["dashLength"], -1)
	if dash <= 0 {
		dash = 1.5
	}
	gap := toFloatOr(obj["gapLength"], -1)
	if gap <= 0 {
		gap = 1.0
	}
	const eps = 0.01
	switch style {
	case "dashed":
		return &LineDash{Dashes: []float64{mathMax(0.05, dash), mathMax(0.05, gap)}, Cap: "butt"}
	case "dotted":
		return &LineDash{Dashes: []float64{eps, mathMax(0.05, gap) + sw}, Cap: "round"}
	default:
		visualDash := mathMax(dash, sw*1.2)
		dashSeg := mathMax(eps, visualDash-sw)
		gapSeg := mathMax(0.05, gap) + sw
		return &LineDash{Dashes: []float64{dashSeg, gapSeg, eps, gapSeg}, Cap: "round"}
	}
}
