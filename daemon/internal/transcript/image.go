package transcript

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const maxImage = 32 << 20

var errNoImage = fmt.Errorf("%w: no such image", errs.NotFound)

// Image returns the n-th image of an item and its type.
func (d Dirs) Image(s Source, itemID string, n int) (mime string, data []byte, err error) {
	it, err := itemAt(s, itemID)
	if err != nil {
		return "", nil, err
	}
	img, ok := it.Image(n)
	if !ok {
		return "", nil, errNoImage
	}
	if data = img.Data; img.Path != "" {
		if data, err = d.readImage(s, img.Path); err != nil {
			return "", nil, err
		}
	}
	// What the transcript calls it doesn't count: the bytes have to be one.
	mime = http.DetectContentType(data)
	if !agent.ShowableImage(mime) {
		return "", nil, fmt.Errorf("%w: not an image", errs.Forbidden)
	}
	return mime, data, nil
}

// itemAt reads the line an item came from again. Ids are "<offset>.<index>".
func itemAt(s Source, id string) (agent.Item, error) {
	at, idx, _ := strings.Cut(id, ".")
	off, err1 := strconv.ParseInt(at, 10, 64)
	i, err2 := strconv.Atoi(idx)
	if err1 != nil || err2 != nil || off < 0 || i < 0 {
		return agent.Item{}, errNoImage
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return agent.Item{}, err
	}
	defer f.Close()
	if off > 0 { // only where a line starts
		var b [1]byte
		if _, err := f.ReadAt(b[:], off-1); err != nil || b[0] != '\n' {
			return agent.Item{}, errNoImage
		}
	}
	line, err := bufio.NewReaderSize(io.NewSectionReader(f, off, maxLine), blockSize).ReadBytes('\n')
	if err != nil {
		return agent.Item{}, errNoImage
	}
	if items := s.parse(line, off); i < len(items) {
		return items[i], nil
	}
	return agent.Item{}, errNoImage
}

// readImage reads either:
//  1. a file agy keeps next to its transcript (<conversation>/.system_generated/logs),
//     staying strictly inside that conversation's folder (§12 S13), or
//  2. an ACP user-attached image directly inside <s.Opts.Cwd>/.tofu/attachments/
//     when the transcript itself resides inside d (AGENTS.md rule 5).
func (d Dirs) readImage(s Source, path string) ([]byte, error) {
	outside := fmt.Errorf("%w: the image is outside its conversation", errs.Forbidden)
	cleanSrc := filepath.Clean(s.Path)
	cleanPath := filepath.Clean(path)

	conv := filepath.Dir(filepath.Dir(filepath.Dir(cleanSrc)))
	if d.holds(conv) {
		if rel, err := filepath.Rel(conv, cleanPath); err == nil && filepath.IsLocal(rel) {
			return readBoundedFromRoot(conv, rel)
		}
	}

	if s.Opts.Cwd != "" && d.holds(cleanSrc) {
		cwdClean := filepath.Clean(s.Opts.Cwd)
		attDir := filepath.Join(cwdClean, ".tofu", "attachments")
		if rel, err := filepath.Rel(attDir, cleanPath); err == nil &&
			rel != "." && rel != ".." && filepath.IsLocal(rel) && !strings.ContainsAny(rel, `/\`) {
			if !isPlainDir(filepath.Join(cwdClean, ".tofu")) || !isPlainDir(attDir) {
				return nil, outside
			}
			fi, err := os.Lstat(cleanPath)
			if err != nil {
				if os.IsNotExist(err) {
					return nil, errNoImage
				}
				return nil, outside
			}
			if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !fi.Mode().IsRegular() {
				return nil, outside
			}
			return readBoundedFromRoot(cwdClean, filepath.Join(".tofu", "attachments", rel))
		}
	}

	return nil, outside
}

func readBoundedFromRoot(rootDir, rel string) ([]byte, error) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, errNoImage
	}
	defer root.Close()
	f, err := root.Open(rel) // doesn't follow links out of the folder
	if err != nil {
		return nil, errNoImage
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() > maxImage {
		return nil, errNoImage
	}
	return io.ReadAll(io.LimitReader(f, maxImage))
}

func isPlainDir(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil {
		return false
	}
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 && fi.IsDir()
}

// holds tells whether path is strictly below one of the folders.
func (d Dirs) holds(path string) bool {
	for _, dir := range d {
		if rel, err := filepath.Rel(dir, path); err == nil && rel != "." && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}
