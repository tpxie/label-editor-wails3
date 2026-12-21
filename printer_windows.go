//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winspool               = syscall.NewLazyDLL("winspool.drv")
	procOpenPrinterW       = winspool.NewProc("OpenPrinterW")
	procClosePrinter       = winspool.NewProc("ClosePrinter")
	procStartDocPrinterW   = winspool.NewProc("StartDocPrinterW")
	procEndDocPrinter      = winspool.NewProc("EndDocPrinter")
	procStartPagePrinter   = winspool.NewProc("StartPagePrinter")
	procEndPagePrinter     = winspool.NewProc("EndPagePrinter")
	procWritePrinter       = winspool.NewProc("WritePrinter")
	procEnumPrintersW      = winspool.NewProc("EnumPrintersW")
	procGetDefaultPrinterW = winspool.NewProc("GetDefaultPrinterW")
)

type printerInfo4 struct {
	PrinterName *uint16
	ServerName  *uint16
	Attributes  uint32
}

type docInfo1 struct {
	DocName    *uint16
	OutputFile *uint16
	DataType   *uint16
}

const (
	printerEnumLocal       = 0x00000002
	printerEnumConnections = 0x00000004
)

func platformGetDefaultPrinter() string {
	var size uint32
	r1, _, _ := procGetDefaultPrinterW.Call(0, uintptr(unsafe.Pointer(&size)))
	if r1 != 0 || size == 0 {
		return ""
	}
	buf := make([]uint16, size)
	r1, _, _ = procGetDefaultPrinterW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r1 == 0 {
		return ""
	}
	name := syscall.UTF16ToString(buf)
	runtime.KeepAlive(buf)
	return name
}

func platformListPrinters() ([]PrinterInfo, error) {
	defaultName := platformGetDefaultPrinter()
	var needed, returned uint32
	flags := uintptr(printerEnumLocal | printerEnumConnections)
	procEnumPrintersW.Call(flags, 0, 4, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		// 再次调用区分“没有打印机”与错误
		r1, _, e := procEnumPrintersW.Call(flags, 0, 4, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
		if r1 == 0 && needed == 0 {
			if e != nil && e != syscall.Errno(0) && e != syscall.ERROR_INSUFFICIENT_BUFFER {
				return nil, fmt.Errorf("枚举打印机失败：%v", e)
			}
		}
		return []PrinterInfo{}, nil
	}
	buf := make([]byte, needed)
	r1, _, e := procEnumPrintersW.Call(flags, 0, 4, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r1 == 0 {
		return nil, fmt.Errorf("枚举打印机失败：%v", e)
	}
	out := make([]PrinterInfo, 0, returned)
	seen := map[string]bool{}
	structSize := unsafe.Sizeof(printerInfo4{})
	base := unsafe.Pointer(&buf[0])
	for i := uint32(0); i < returned; i++ {
		p := (*printerInfo4)(unsafe.Add(base, uintptr(i)*structSize))
		if p.PrinterName == nil {
			continue
		}
		name := windows.UTF16PtrToString(p.PrinterName)
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, PrinterInfo{Name: name, IsDefault: name == defaultName})
	}
	runtime.KeepAlive(buf)
	return out, nil
}

func lastErrString(err error) string {
	if err == nil || err == syscall.Errno(0) {
		return "未知错误"
	}
	return err.Error()
}

// platformSendRawPrint 通过 Windows 打印后台处理程序向本机打印机发送 RAW 数据（TSPL）。
func platformSendRawPrint(printerName string, data []byte) error {
	printerName = strings.TrimSpace(printerName)
	if printerName == "" {
		return errors.New("打印机名称为空")
	}
	if len(data) == 0 {
		return errors.New("打印数据为空")
	}
	namePtr, err := syscall.UTF16PtrFromString(printerName)
	if err != nil {
		return fmt.Errorf("打印机名称无效：%v", err)
	}
	var handle syscall.Handle
	r1, _, e := procOpenPrinterW.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(unsafe.Pointer(&handle)), 0)
	if r1 == 0 {
		return fmt.Errorf("无法打开打印机「%s」：%s（请确认打印机已安装、名称正确并处于联机状态）", printerName, lastErrString(e))
	}
	defer procClosePrinter.Call(uintptr(handle))

	docName, _ := syscall.UTF16PtrFromString("TSPL Label Job")
	dataType, _ := syscall.UTF16PtrFromString("RAW")
	doc := docInfo1{DocName: docName, OutputFile: nil, DataType: dataType}
	r1, _, e = procStartDocPrinterW.Call(uintptr(handle), 1, uintptr(unsafe.Pointer(&doc)))
	if r1 == 0 {
		return fmt.Errorf("创建打印任务失败（%s）：%s", printerName, lastErrString(e))
	}
	docStarted := true
	defer func() {
		if docStarted {
			procEndDocPrinter.Call(uintptr(handle))
		}
	}()

	r1, _, e = procStartPagePrinter.Call(uintptr(handle))
	if r1 == 0 {
		return fmt.Errorf("启动打印页失败（%s）：%s", printerName, lastErrString(e))
	}
	pageStarted := true
	defer func() {
		if pageStarted {
			procEndPagePrinter.Call(uintptr(handle))
		}
	}()

	var written uint32
	r1, _, e = procWritePrinter.Call(uintptr(handle), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&written)))
	if r1 == 0 {
		return fmt.Errorf("写入打印机失败（%s）：%s", printerName, lastErrString(e))
	}
	if int(written) != len(data) {
		return fmt.Errorf("写入打印机数据不完整（%s）：已写入 %d / %d 字节", printerName, written, len(data))
	}
	runtime.KeepAlive(namePtr)
	runtime.KeepAlive(docName)
	runtime.KeepAlive(dataType)
	runtime.KeepAlive(&doc)
	runtime.KeepAlive(data)
	return nil
}
