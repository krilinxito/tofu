//go:build windows

package auth

import (
	"fmt"
	"os/exec"
	"os/user"
)

// restrictToUser removes inherited ACEs and grants full control to the
// current user only.
func restrictToUser(path string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	out, err := exec.Command("icacls", path, "/inheritance:r", "/grant:r", u.Username+":F").CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls: %v: %s", err, out)
	}
	return nil
}
