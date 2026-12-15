package board

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Roadmap is .tofu/roadmap.md: its text, plus the milestones read from it
// (## headings with a checklist under each).
type Roadmap struct {
	Text       string      `json:"text"`
	ETag       string      `json:"etag"` // "" = no file yet
	Milestones []Milestone `json:"milestones"`
}

type Milestone struct {
	Title string `json:"title"`
	Items []Item `json:"items"`
}

type Item struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// Milestones reads the headings and checklists; other text is ignored.
func Milestones(text string) []Milestone {
	out := []Milestone{}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if h, ok := strings.CutPrefix(t, "## "); ok {
			out = append(out, Milestone{Title: strings.TrimSpace(h), Items: []Item{}})
			continue
		}
		if len(out) == 0 {
			continue
		}
		for _, mark := range []struct {
			p    string
			done bool
		}{{"- [ ] ", false}, {"- [x] ", true}, {"- [X] ", true}, {"* [ ] ", false}, {"* [x] ", true}} {
			if rest, ok := strings.CutPrefix(t, mark.p); ok {
				m := &out[len(out)-1]
				m.Items = append(m.Items, Item{Text: strings.TrimSpace(rest), Done: mark.done})
				break
			}
		}
	}
	return out
}

func roadmapPath(root string, create bool) (string, error) {
	d, err := dir(root, "", create)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "roadmap.md"), nil
}

// GetRoadmap reads the roadmap; a project without one has an empty one.
func GetRoadmap(root string) (Roadmap, error) {
	empty := Roadmap{Milestones: []Milestone{}}
	p, err := roadmapPath(root, false)
	if errors.Is(err, errs.NotFound) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	b, err := read(p)
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	s := string(b)
	return Roadmap{Text: s, ETag: etag(b), Milestones: Milestones(s)}, nil
}

// PutRoadmap writes the roadmap. ifMatch must be the current ETag, or ""
// when the file doesn't exist yet.
func PutRoadmap(root, ifMatch, text string) (Roadmap, error) {
	if len(text) > maxBody {
		return Roadmap{}, fmt.Errorf("%w: the roadmap is too long", errs.BadRequest)
	}
	old, err := GetRoadmap(root)
	if err != nil {
		return old, err
	}
	if ifMatch != old.ETag {
		return old, fmt.Errorf("%w: the roadmap changed; reload it", errs.Conflict)
	}
	p, err := roadmapPath(root, true)
	if err != nil {
		return old, err
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	b := []byte(text)
	if err := save(p, b); err != nil {
		return old, err
	}
	return Roadmap{Text: text, ETag: etag(b), Milestones: Milestones(text)}, nil
}
