//go:build linux && amd64

package main

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	atFdcwd             = -100
	sysRenameat2        = 316 // Linux x86_64 __NR_renameat2
	renameNoReplaceFlag = 1   // RENAME_NOREPLACE
)

// renameNoReplace atomically renames oldPath to newPath using Linux renameat2(RENAME_NOREPLACE).
// It fails with EEXIST rather than clobbering an existing destination created concurrently.
func renameNoReplace(oldPath, newPath string) error {
	oldPtr, err := syscall.BytePtrFromString(oldPath)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: err}
	}
	newPtr, err := syscall.BytePtrFromString(newPath)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: err}
	}
	dirfd := atFdcwd
	_, _, errno := syscall.Syscall6(
		sysRenameat2,
		uintptr(dirfd),
		uintptr(unsafe.Pointer(oldPtr)),
		uintptr(dirfd),
		uintptr(unsafe.Pointer(newPtr)),
		uintptr(renameNoReplaceFlag),
		0,
	)
	if errno != 0 {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: errno}
	}
	return nil
}
