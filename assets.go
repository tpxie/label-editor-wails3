package main

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"sync"
)

//go:embed all:frontend/dist
var embeddedFrontend embed.FS

// 字体以 gzip 压缩形式内嵌，避免同一份 21MB 字体在二进制中重复出现。
//
//go:embed assets/fonts/NotoSansSC-Regular.ttf.gz
var fontRegularGZ []byte

//go:embed assets/fonts/NotoSansSC-Bold.ttf.gz
var fontBoldGZ []byte

var (
	fontDecodeOnce   sync.Once
	fontRegularBytes []byte
	fontBoldBytes    []byte
	fontDecodeErr    error
)

func decodeEmbeddedFonts() error {
	fontDecodeOnce.Do(func() {
		fontRegularBytes, fontDecodeErr = gunzipBytes(fontRegularGZ)
		if fontDecodeErr != nil {
			fontDecodeErr = fmt.Errorf("解压内嵌常规字体失败：%w", fontDecodeErr)
			return
		}
		fontBoldBytes, fontDecodeErr = gunzipBytes(fontBoldGZ)
		if fontDecodeErr != nil {
			fontDecodeErr = fmt.Errorf("解压内嵌粗体字体失败：%w", fontDecodeErr)
		}
	})
	return fontDecodeErr
}

func gunzipBytes(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func frontendFS() fs.FS {
	sub, err := fs.Sub(embeddedFrontend, "frontend/dist")
	if err != nil {
		panic(err)
	}
	return sub
}
