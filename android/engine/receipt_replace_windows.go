//go:build windows

package engine

import (
	"syscall"
	"unsafe"
)

var receiptMoveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

func replaceReceiptFile(src, dst string) error {
	s, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	d, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	// Same-directory replacement; request write-through on Windows.
	r, _, err := receiptMoveFileEx.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(d)), 0x1|0x8)
	if r == 0 {
		return err
	}
	return nil
}
