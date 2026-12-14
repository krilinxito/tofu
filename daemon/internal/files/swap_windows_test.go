package files

import (
	"path/filepath"
	"syscall"
	"testing"
)

// Saving must not turn a file into a new one: what Windows knows about it
// (who may read it, its attributes) stays.
func TestWriteKeepsAttributes(t *testing.T) {
	root, _ := tree(t)
	name, _ := syscall.UTF16PtrFromString(filepath.Join(root, "README.md"))
	if err := syscall.SetFileAttributes(name, syscall.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(root, "README.md", ETag([]byte("# hi\n")), []byte("new")); err != nil {
		t.Fatal(err)
	}
	if a, err := syscall.GetFileAttributes(name); err != nil || a&syscall.FILE_ATTRIBUTE_HIDDEN == 0 {
		t.Fatalf("%x %v", a, err)
	}
}
