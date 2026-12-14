package files

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// MaxEdit is the largest file that can be written. Bigger ones are only
// streamed, and their ETag comes from size and time instead of content.
const MaxEdit = 20 << 20

// writing makes "compare, then replace" one step among Tofu's own writes.
var writing sync.Mutex

// ETag identifies a file's content.
func ETag(b []byte) string {
	h := sha256.Sum256(b)
	return `"` + hex.EncodeToString(h[:16]) + `"`
}

// Write replaces a file's content if it still is what the client last saw
// (ifMatch). It never creates files, and secrets have their own functions.
func Write(root, rel, ifMatch string, body []byte) (string, error) {
	p, err := editable(root, rel)
	if err != nil {
		return "", err
	}
	if IsSecret(p) {
		return "", fmt.Errorf("%w: secret file: change its values one by one", errs.Forbidden)
	}
	if len(body) > MaxEdit {
		return "", fmt.Errorf("%w: too large to edit", errs.BadRequest)
	}
	writing.Lock()
	defer writing.Unlock()
	if _, err := current(p, ifMatch); err != nil {
		return "", err
	}
	if err := replace(p, body); err != nil {
		return "", err
	}
	return ETag(body), nil
}

// editable resolves a path that may be written. Git's own files are left
// alone: a broken one can lose work, and its hooks run by themselves.
func editable(root, rel string) (string, error) {
	p, err := Resolve(root, rel)
	if err != nil {
		return "", err
	}
	in, err := filepath.Rel(root, p)
	if err != nil {
		return "", err
	}
	for _, seg := range strings.Split(filepath.ToSlash(in), "/") {
		if strings.EqualFold(seg, ".git") {
			return "", fmt.Errorf("%w: files in .git can't be edited", errs.Forbidden)
		}
	}
	return p, nil
}

// current reads a file that is about to change, and checks that it is the
// version the client has.
func current(p, ifMatch string) ([]byte, error) {
	if ifMatch == "" {
		return nil, fmt.Errorf("%w: If-Match is required", errs.BadRequest)
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: not a file", errs.BadRequest)
	}
	if st.Size() > MaxEdit {
		return nil, fmt.Errorf("%w: too large to edit", errs.BadRequest)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if ETag(b) != ifMatch {
		return nil, fmt.Errorf("%w: the file changed on the device", errs.Conflict)
	}
	return b, nil
}

// replace swaps a file's content in one step: a crash or a full disk leaves
// the old version, never half of the new one.
func replace(p string, body []byte) error {
	st, err := os.Stat(p)
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0o200 == 0 {
		return fmt.Errorf("%w: the file is read-only", errs.Forbidden)
	}
	tmp := filepath.Join(filepath.Dir(p), ".tofu-"+strings.ToLower(rand.Text()[:10])+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return denied(err)
	}
	_, err = f.Write(body)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = swap(tmp, p, st.Mode().Perm())
	}
	if err != nil {
		if _, gone := os.Stat(p); errors.Is(gone, fs.ErrNotExist) {
			// The system can fail halfway, with the old file already out.
			return os.Rename(tmp, p)
		}
		os.Remove(tmp)
		return denied(err)
	}
	return nil
}

// denied says why a write failed, without the device's full path.
func denied(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Errorf("%w: can't write the file: %v", errs.Forbidden, err)
}
