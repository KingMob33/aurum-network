//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var crypt32 = syscall.NewLazyDLL("crypt32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var protectProc = crypt32.NewProc("CryptProtectData")
var unprotectProc = crypt32.NewProc("CryptUnprotectData")
var freeProc = kernel32.NewProc("LocalFree")
var moveProc = kernel32.NewProc("MoveFileExW")

type dataBlob struct {
	size uint32
	data *byte
}

func dpapi(b []byte, protect bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty DPAPI input")
	}
	in := dataBlob{uint32(len(b)), &b[0]}
	var out dataBlob
	proc := unprotectProc
	if protect {
		proc = protectProc
	}
	// CRYPTPROTECT_UI_FORBIDDEN; no LOCAL_MACHINE flag: Windows current user.
	r, _, e := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(b)
	if r == 0 {
		return nil, e
	}
	if out.data == nil {
		return nil, errors.New("empty DPAPI output")
	}
	defer freeProc.Call(uintptr(unsafe.Pointer(out.data)))
	if out.size == 0 || out.size > 65536 {
		return nil, errors.New("invalid DPAPI output size")
	}
	src := unsafe.Slice(out.data, int(out.size))
	result := append([]byte(nil), src...)
	for i := range src {
		src[i] = 0
	}
	return result, nil
}
func replaceWindows(src, dst string) error {
	s, e := syscall.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	d, e := syscall.UTF16PtrFromString(dst)
	if e != nil {
		return e
	}
	// MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH, same directory/volume.
	r, _, e := moveProc.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(d)), 9)
	if r == 0 {
		return e
	}
	return nil
}
func initWindowsHistory(scope string) (*History, func(), error) {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" || !filepath.IsAbs(root) {
		return nil, nil, errors.New("LOCALAPPDATA unavailable")
	}
	profile := os.Getenv("AURUM_CHAT_HISTORY_PROFILE")
	var storage string

	switch profile {
	case "testnet-2":
		storage = "AurumDesktopTestnet2"
	case "", "public-alpha":
		storage = "AurumDesktopPublicAlpha"
	case "audit-15o":
		storage = "AurumDesktopPublicAlphaAudit15O"
	default:
		return nil, nil, errors.New("invalid history profile")
	}

	dir := filepath.Join(root, storage, "chat-history-v053", digest(scope))
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, nil, e
	}
	p, e := syscall.UTF16PtrFromString(filepath.Join(dir, "history.lock"))
	if e != nil {
		return nil, nil, e
	}
	handle, e := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		return nil, nil, errors.New("history already in use or inaccessible")
	}
	closeLock := func() { syscall.CloseHandle(handle) }
	h, e := openHistory(dir, scope, func(b []byte) ([]byte, error) { return dpapi(b, true) }, func(b []byte) ([]byte, error) { return dpapi(b, false) }, replaceWindows)
	if e != nil {
		closeLock()
		return nil, nil, e
	}
	return h, closeLock, nil
}
