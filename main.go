package main

import (
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("初始化数据目录失败: %v", err)
	}
	srv, err := NewServer(cfg)
	if err != nil {
		log.Fatalf("初始化服务失败: %v", err)
	}
	srv.Start()
	if err := srv.StartMCP(""); err != nil {
		log.Printf("MCP 服务启动失败（端口可能被占用）: %v", err)
	}

	app := application.New(application.Options{
		Name:        "label-editor",
		Description: "标签工坊 · 标签模板编辑与宿主机打印",
		Assets: application.AssetOptions{
			Handler: srv.Handler(),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Frameless:        true,
		Title:            "标签工坊 · 标签编辑与打印",
		Width:            1440,
		Height:           900,
		MinWidth:         960,
		MinHeight:        640,
		BackgroundColour: application.NewRGB(246, 248, 251),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		srv.Close()
		log.Printf("应用运行失败: %v", err)
		os.Exit(1)
	}
	srv.Close()
}
