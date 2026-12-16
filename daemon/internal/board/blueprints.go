package board

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// A project's team blueprints (ADR 0025): one JSON file each in
// .tofu/blueprints, so they travel with git. Only that folder is read or
// written, through the same checks as the board (S5).

const (
	maxBlueprintFile = 256 << 10
	maxBlueprints    = 200
)

var blueprintSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// BlueprintSlug is the file name for a blueprint called name: lowercase
// letters, digits and -, up to 40.
func BlueprintSlug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	return s
}

// projectFile is what a blueprint file holds.
type projectFile struct {
	Name string     `json:"name"`
	Team store.Team `json:"team"`
}

// ListBlueprints reads the project's blueprints by file name. Files that
// don't read as one are skipped.
func ListBlueprints(root string) ([]store.Blueprint, error) {
	d, err := dir(root, "blueprints", false)
	if errors.Is(err, errs.NotFound) {
		return []store.Blueprint{}, nil
	}
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(d)
	if err != nil {
		return nil, err
	}
	out := []store.Blueprint{}
	for _, e := range ents {
		slug, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() || !blueprintSlug.MatchString(slug) || len(out) == maxBlueprints {
			continue
		}
		p := filepath.Join(d, e.Name())
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() || st.Size() > maxBlueprintFile {
			continue
		}
		b, err := os.ReadFile(p)
		var f projectFile
		if err != nil || json.Unmarshal(b, &f) != nil || len(f.Team.Members) == 0 {
			continue
		}
		if f.Name == "" {
			f.Name = slug
		}
		out = append(out, store.Blueprint{ID: slug, Name: f.Name, Team: f.Team, Source: "project", UpdatedAt: st.ModTime().Unix()})
	}
	return out, nil
}

// SaveBlueprint writes a blueprint to .tofu/blueprints/<slug>.json. An
// existing file is replaced only when replace is set.
func SaveBlueprint(root string, b store.Blueprint, replace bool) (store.Blueprint, error) {
	slug := BlueprintSlug(b.Name)
	if !blueprintSlug.MatchString(slug) {
		return b, fmt.Errorf("%w: a blueprint's name needs a letter or digit", errs.BadRequest)
	}
	d, err := dir(root, "blueprints", true)
	if err != nil {
		return b, err
	}
	p := filepath.Join(d, slug+".json")
	if st, err := os.Lstat(p); err == nil && (!replace || !st.Mode().IsRegular()) {
		return b, fmt.Errorf("%w: the project already has a blueprint %s", errs.Conflict, slug)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return b, err
	}
	data, err := json.MarshalIndent(projectFile{Name: b.Name, Team: b.Team}, "", "  ")
	if err != nil {
		return b, err
	}
	if err := save(p, append(data, '\n')); err != nil {
		return b, err
	}
	return store.Blueprint{ID: slug, Name: b.Name, Team: b.Team, Source: "project"}, nil
}
