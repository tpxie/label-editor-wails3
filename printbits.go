package main

// Bitmap 位图打包格式：每行按字节对齐（ceil(w/8) 字节），MSB 在左，1 = 打印黑点。
type Bitmap struct {
	Bits     []byte
	RowBytes int
	Width    int
	Height   int
	X        int
	Y        int
}

func rgbaToGray(rgba []byte, w, h int) []float32 {
	gray := make([]float32, w*h)
	for i, p := 0, 0; i < w*h; i, p = i+1, p+4 {
		a := float64(rgba[p+3]) / 255.0
		r := float64(rgba[p])*a + 255*(1-a)
		g := float64(rgba[p+1])*a + 255*(1-a)
		b := float64(rgba[p+2])*a + 255*(1-a)
		gray[i] = float32(0.299*r + 0.587*g + 0.114*b)
	}
	return gray
}

func grayToBits(gray []float32, w, h int, threshold float64, dither, invert bool) Bitmap {
	rowBytes := (w + 7) / 8
	bits := make([]byte, rowBytes*h)
	buf := make([]float32, len(gray))
	copy(buf, gray)
	if invert {
		for k := range buf {
			buf[k] = 255 - buf[k]
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			old := float64(buf[idx])
			black := old < threshold
			if dither {
				newVal := 255.0
				if black {
					newVal = 0
				}
				err := old - newVal
				if x+1 < w {
					buf[idx+1] += float32(err * 7 / 16)
				}
				if y+1 < h {
					row := idx + w
					if x > 0 {
						buf[row-1] += float32(err * 3 / 16)
					}
					buf[row] += float32(err * 5 / 16)
					if x+1 < w {
						buf[row+1] += float32(err * 1 / 16)
					}
				}
			}
			if black {
				bits[y*rowBytes+(x>>3)] |= byte(0x80 >> uint(x&7))
			}
		}
	}
	return Bitmap{Bits: bits, RowBytes: rowBytes, Width: w, Height: h}
}

func alphaToBits(alpha []byte, w, h int, threshold int) Bitmap {
	rowBytes := (w + 7) / 8
	bits := make([]byte, rowBytes*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if int(alpha[y*w+x]) >= threshold {
				bits[y*rowBytes+(x>>3)] |= byte(0x80 >> uint(x&7))
			}
		}
	}
	return Bitmap{Bits: bits, RowBytes: rowBytes, Width: w, Height: h}
}

type FitResult struct {
	SX, SY, SW, SH float64
	DX, DY, DW, DH float64
}

func fitRect(sw, sh, dw, dh float64, fit string) FitResult {
	if fit == "fill" || sw == 0 || sh == 0 || dw == 0 || dh == 0 {
		return FitResult{SX: 0, SY: 0, SW: sw, SH: sh, DX: 0, DY: 0, DW: dw, DH: dh}
	}
	if fit == "cover" {
		scaleC := mathMax(dw/sw, dh/sh)
		cw, ch := dw/scaleC, dh/scaleC
		return FitResult{SX: (sw - cw) / 2, SY: (sh - ch) / 2, SW: cw, SH: ch, DX: 0, DY: 0, DW: dw, DH: dh}
	}
	scaleI := mathMin(dw/sw, dh/sh)
	iw, ih := sw*scaleI, sh*scaleI
	return FitResult{SX: 0, SY: 0, SW: sw, SH: sh, DX: (dw - iw) / 2, DY: (dh - ih) / 2, DW: iw, DH: ih}
}

func mathMax(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func mathMin(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
