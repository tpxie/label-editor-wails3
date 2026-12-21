package main

import (
	"fmt"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

var (
	fontOnce    sync.Once
	fontRegular *opentype.Font
	fontBold    *opentype.Font
	fontLoadErr error
)

func loadFonts() error {
	fontOnce.Do(func() {
		if err := decodeEmbeddedFonts(); err != nil {
			fontLoadErr = err
			return
		}
		fontRegular, fontLoadErr = opentype.Parse(fontRegularBytes)
		if fontLoadErr != nil {
			return
		}
		fontBold, fontLoadErr = opentype.Parse(fontBoldBytes)
	})
	return fontLoadErr
}

func labelFont(weight string) (*opentype.Font, error) {
	if err := loadFonts(); err != nil {
		return nil, fmt.Errorf("中文字体加载失败：%w", err)
	}
	if weight == "bold" {
		return fontBold, nil
	}
	return fontRegular, nil
}

// labelFace 每次返回独立的 font.Face，避免并发渲染时共享内部缓冲区。
func labelFace(weight string, px float64) (font.Face, error) {
	f, err := labelFont(weight)
	if err != nil {
		return nil, err
	}
	if px < 1 {
		px = 1
	}
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    px,
		DPI:     72,
		Hinting: font.HintingNone,
	})
}

func measureText(face font.Face, s string) float64 {
	return float64(font.MeasureString(face, s)) / 64.0
}
