package integrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// BackupSuffix is added to a config file's name for the copy made before
// Tofu changes it.
const BackupSuffix = ".tofu.bak"

// editJSON applies edit to a JSON object file and reports whether the file
// changed. A missing file counts as {}. A file that isn't plain JSON is left
// alone. The previous version is kept as *.tofu.bak.
func editJSON(path string, edit func(*object) error) (changed bool, err error) {
	// Write through symlinks (dotfile repos) instead of replacing them.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	old, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return false, err
	}
	text := bytes.TrimPrefix(old, []byte("\xef\xbb\xbf"))
	var o object
	if len(bytes.TrimSpace(text)) > 0 {
		if err := json.Unmarshal(text, &o); err != nil {
			return false, fmt.Errorf("%s is not valid JSON, so it was left alone: %w", path, err)
		}
	}
	before, _ := compact(o)
	if err := edit(&o); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	after, err := compact(o)
	if err != nil {
		return false, err
	}
	if bytes.Equal(before, after) {
		return false, nil
	}
	var out bytes.Buffer
	if err := json.Indent(&out, after, "", indentOf(text)); err != nil {
		return false, err
	}
	out.WriteByte('\n')
	mode := fs.FileMode(0o600)
	if !missing {
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
		if err := os.WriteFile(path+BackupSuffix, old, mode); err != nil {
			return false, fmt.Errorf("backup: %w", err)
		}
	}
	return true, writeAtomic(path, out.Bytes(), mode)
}

func compact(o object) ([]byte, error) {
	if o == nil {
		o = object{}
	}
	raw, err := o.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = json.Compact(&b, raw)
	return b.Bytes(), err
}

// indentOf returns the file's own indentation (two spaces by default).
func indentOf(text []byte) string {
	i := bytes.IndexByte(text, '\n')
	if i < 0 {
		return "  "
	}
	rest := text[i+1:]
	n := len(rest) - len(bytes.TrimLeft(rest, " \t"))
	if n == 0 || n > 8 {
		return "  "
	}
	return string(rest[:n])
}

func writeAtomic(path string, b []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tofu-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	err = errors.Join(err, tmp.Chmod(mode), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
