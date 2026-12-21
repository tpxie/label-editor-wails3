package main

type PrinterInfo struct {
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault"`
}

// 这些函数变量在测试中可替换，避免开发/测试期间触碰真实打印机。
var (
	listSystemPrinters      = platformListPrinters
	getSystemDefaultPrinter = platformGetDefaultPrinter
	sendRawPrint            = platformSendRawPrint
)
