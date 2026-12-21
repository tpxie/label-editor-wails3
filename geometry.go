package main

import "math"

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type AABB struct {
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	W  float64 `json:"w"`
	H  float64 `json:"h"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}

func mmToDots(mm, dpi float64) int {
	return int(math.Floor(toFloat(mm)*dpi/25.4 + 0.5))
}

func normDeg(deg float64) float64 {
	d := toFloat(deg)
	d = math.Mod(math.Mod(d, 360)+360, 360)
	return math.Mod(math.Round(d/90)*90, 360)
}

func rotatePoint(px, py, cx, cy, deg float64) Point {
	r := deg * math.Pi / 180
	cos, sin := math.Cos(r), math.Sin(r)
	dx, dy := px-cx, py-cy
	return Point{X: cx + dx*cos - dy*sin, Y: cy + dx*sin + dy*cos}
}

func geoCenter(g map[string]any) Point {
	return Point{X: toFloat(g["x"]) + toFloat(g["w"])/2, Y: toFloat(g["y"]) + toFloat(g["h"])/2}
}

func localToDoc(g map[string]any, lx, ly float64) Point {
	c := geoCenter(g)
	return rotatePoint(toFloat(g["x"])+lx, toFloat(g["y"])+ly, c.X, c.Y, normDeg(toFloat(g["rotation"])))
}

func docToLocal(g map[string]any, px, py float64) Point {
	c := geoCenter(g)
	p := rotatePoint(px, py, c.X, c.Y, -normDeg(toFloat(g["rotation"])))
	return Point{X: p.X - toFloat(g["x"]), Y: p.Y - toFloat(g["y"])}
}

func getAABB(g map[string]any) AABB {
	x, y, w, h := toFloat(g["x"]), toFloat(g["y"]), toFloat(g["w"]), toFloat(g["h"])
	pts := []Point{
		localToDoc(g, 0, 0),
		localToDoc(g, w, 0),
		localToDoc(g, w, h),
		localToDoc(g, 0, h),
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		minX = math.Min(minX, p.X)
		minY = math.Min(minY, p.Y)
		maxX = math.Max(maxX, p.X)
		maxY = math.Max(maxY, p.Y)
	}
	_ = x
	_ = y
	return AABB{X: minX, Y: minY, W: maxX - minX, H: maxY - minY, X2: maxX, Y2: maxY}
}

func lineEndpoints(g map[string]any) (Point, Point) {
	return localToDoc(g, 0, 0), localToDoc(g, toFloat(g["w"]), toFloat(g["h"]))
}
