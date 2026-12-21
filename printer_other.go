//go:build !windows

package main

import "errors"

func platformGetDefaultPrinter() string { return "" }

func platformListPrinters() ([]PrinterInfo, error) {
	return []PrinterInfo{}, nil
}

func platformSendRawPrint(printerName string, data []byte) error {
	return errors.New("仅支持在 Windows 宿主机上调用本机打印机")
}
