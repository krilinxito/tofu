package files

import (
	"os"
	"syscall"
	"unsafe"
)

var replaceFile = syscall.NewLazyDLL("kernel32.dll").NewProc("ReplaceFileW")

// swap puts tmp in p's place. Unlike a rename, ReplaceFile keeps who may
// read p, its attributes and its creation date.
func swap(tmp, p string, _ os.FileMode) error {
	to, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	from, err := syscall.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	const ignoreMergeErrors = 2
	r, _, e := replaceFile.Call(uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(from)), 0, ignoreMergeErrors, 0, 0)
	if r == 0 {
		return &os.PathError{Op: "replace", Path: p, Err: e}
	}
	return nil
}
