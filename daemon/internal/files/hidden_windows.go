//go:build windows

package files

import "syscall"

// hidden reports Windows hidden/system folders (e.g. "Application Data").
func hidden(p string) bool {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	a, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return a&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
}
