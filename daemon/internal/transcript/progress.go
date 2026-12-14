package transcript

import (
	"bufio"
	"io"
	"os"
	"sync"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// Progress follows the goal and steps of conversations. A page only has the
// latest items, and these may have been set long before, so each file is
// read once from its start and then only what is added to it.
type Progress struct {
	mu    sync.Mutex
	files map[string]*progressFile
}

type progressFile struct {
	mu  sync.Mutex
	end int64 // read up to here
	p   agent.Progress
}

// Of returns where a conversation stands now.
func (t *Progress) Of(s Source) (agent.Progress, error) {
	t.mu.Lock()
	if t.files == nil {
		t.files = map[string]*progressFile{}
	}
	pf := t.files[s.Path]
	if pf == nil {
		pf = &progressFile{}
		t.files[s.Path] = pf
	}
	t.mu.Unlock()

	pf.mu.Lock()
	defer pf.mu.Unlock()
	err := pf.read(s)
	return pf.p.Clone(), err
}

func (pf *progressFile) read(s Source) error {
	f, err := os.Open(s.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() < pf.end { // another file took its place
		pf.end, pf.p = 0, agent.Progress{}
	}
	r := bufio.NewReaderSize(io.NewSectionReader(f, pf.end, st.Size()-pf.end), blockSize)
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return nil // an unfinished line is read next time
		} else if err != nil {
			return err
		}
		pf.end += int64(len(line))
		pf.p.Read(s.Kind, line, s.Opts)
	}
}
