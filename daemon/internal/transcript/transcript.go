// Package transcript reads the agents' own conversation logs in pages, for
// the reader view (DESIGN §9.6). The files are append-only JSONL and can
// reach tens of megabytes, so nothing reads them whole.
package transcript

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const (
	blockSize = 256 << 10
	// maxBack bounds how much one page reads backwards; a page that finds
	// little in it just asks the client to come back for more.
	maxBack = 16 << 20
	// maxForward bounds one step forward, except for a single longer line.
	maxForward = 4 << 20
	maxLine    = 64 << 20
)

// Page is a run of items and the byte range they came from.
type Page struct {
	Items []agent.Item `json:"items"`
	Start int64        `json:"start"` // pass as before= for the previous page
	End   int64        `json:"end"`   // pass as after= for what comes next
}

// Source is one transcript file and how to read it.
type Source struct {
	Path string
	Kind string // agent kind
	Opts agent.LineOpts
}

// Dirs are the folders transcripts may be in. Paths come from what agents
// report, so they are checked before anything is opened (§12 S12).
type Dirs []string

// DefaultDirs are where Claude Code and agy keep their logs.
func DefaultDirs(home, claudeDir string) Dirs {
	d := Dirs{filepath.Join(home, ".claude", "projects"), filepath.Join(home, ".gemini", "antigravity-cli", "brain")}
	if claudeDir != "" {
		d = append(d, filepath.Join(claudeDir, "projects"))
	}
	return d
}

// Check refuses anything that isn't a .jsonl file below one of the folders.
func (d Dirs) Check(path string) error {
	path = filepath.Clean(path)
	if filepath.IsAbs(path) && strings.EqualFold(filepath.Ext(path), ".jsonl") && d.holds(path) {
		return regular(path)
	}
	return fmt.Errorf("%w: not an agent transcript", errs.Forbidden)
}

func regular(path string) error {
	st, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: the agent's transcript is gone", errs.NotFound)
	case err != nil:
		return err
	case !st.Mode().IsRegular():
		return fmt.Errorf("%w: not an agent transcript", errs.Forbidden)
	}
	return nil
}

// Size returns the current length of a transcript.
func Size(path string) (int64, error) {
	f, err := os.Open(path) // an open handle has the real size on Windows
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// Before returns the last items that end at or before offset `end`
// (negative = the end of the file): at least `want` if there are that many,
// starting at something the user said where possible.
func Before(s Source, end int64, want int) (Page, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return Page{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Page{}, err
	}
	if end < 0 || end > st.Size() {
		end = st.Size()
	}
	var (
		pos   = end  // start of what was read
		rest  []byte // bytes from pos that aren't split into lines yet
		pages [][]agent.Item
		count int
		first = true
		out   = Page{Start: end, End: end}
	)
	for pos > 0 && (end-pos < maxBack || out.Start == end || first) {
		n := min(int64(blockSize), pos)
		block := make([]byte, n, int(n)+len(rest))
		if _, err := f.ReadAt(block, pos-n); err != nil && err != io.EOF {
			return Page{}, err
		}
		pos -= n
		rest = append(block, rest...)
		if first {
			// Drop a line that is still being written.
			i := bytes.LastIndexByte(rest, '\n')
			if i < 0 {
				continue
			}
			rest, first = rest[:i+1], false
			out.Start, out.End = pos+int64(i)+1, pos+int64(i)+1
		}
		for {
			i := bytes.LastIndexByte(rest[:max(len(rest)-1, 0)], '\n')
			if i < 0 && pos > 0 || len(rest) == 0 {
				break // its start hasn't been read yet
			}
			at := pos + int64(i) + 1
			items := s.parse(rest[i+1:], at)
			rest, out.Start = rest[:i+1], at
			if len(items) == 0 {
				continue
			}
			pages, count = append(pages, items), count+len(items)
			if count >= want && (items[0].Kind == agent.ItemUser || count >= 3*want) {
				pos = 0
				break
			}
		}
	}
	slices.Reverse(pages)
	out.Items = slices.Concat(pages...)
	return out, nil
}

// After returns the items written since offset `start`.
func After(s Source, start int64) (Page, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return Page{}, err
	}
	defer f.Close()
	var buf []byte
	for limit := int64(maxForward); ; limit *= 4 {
		if buf, err = io.ReadAll(io.NewSectionReader(f, start, limit)); err != nil {
			return Page{}, err
		}
		if bytes.IndexByte(buf, '\n') >= 0 || int64(len(buf)) < limit || limit >= maxLine {
			break
		}
	}
	p := Page{Start: start, End: start}
	for {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return p, nil
		}
		p.Items = append(p.Items, s.parse(buf[:i], p.End)...)
		buf, p.End = buf[i+1:], p.End+int64(i)+1
	}
}

// FirstMessage is the first thing the user said, "" if it isn't near the start.
func FirstMessage(s Source) (string, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, blockSize))
	if err != nil {
		return "", err
	}
	for {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return "", nil
		}
		for _, it := range s.parse(buf[:i], 0) {
			if it.Kind == agent.ItemUser && strings.TrimSpace(it.Text) != "" {
				return it.Text, nil
			}
		}
		buf = buf[i+1:]
	}
}

// parse reads one line and names its items after the line's offset, so the
// same item always has the same id.
func (s Source) parse(line []byte, at int64) []agent.Item {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	items := agent.ParseLine(s.Kind, line, s.Opts)
	for i := range items {
		items[i].ID = fmt.Sprintf("%d.%d", at, i)
	}
	return items
}
