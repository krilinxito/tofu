//go:build !windows

package files

import "os"

// swap puts tmp in p's place, with p's permissions.
func swap(tmp, p string, mode os.FileMode) error {
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
