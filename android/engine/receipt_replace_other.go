//go:build !windows

package engine

import (
	"os"
	"path/filepath"
)

func replaceReceiptFile(src, dst string) error {
	if e := os.Rename(src, dst); e != nil {
		return e
	}
	d, e := os.Open(filepath.Dir(dst))
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
