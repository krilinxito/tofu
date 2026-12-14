package files

import (
	"fmt"
	"hash/fnv"
	"os"
)

// Look describes a file or a folder's listing in a few bytes, so two looks
// tell whether it changed. Anything that can't be seen looks the same.
//
// Tofu looks at what is on a client's screen instead of asking the system to
// watch the project (ADR 0010): on Windows, watching a folder stops other
// programs from renaming or deleting it, and that would break agents' work.
func Look(root, rel string) string {
	p, err := Resolve(root, rel)
	if err != nil {
		return ""
	}
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if !st.IsDir() {
		return fmt.Sprint(st.Size(), " ", st.ModTime().UnixNano())
	}
	des, err := os.ReadDir(p)
	if err != nil {
		return ""
	}
	h := fnv.New64a()
	for _, de := range des {
		fmt.Fprintf(h, "%s\x00%t\x00", de.Name(), de.IsDir())
		// A folder's time changes with what's in it, which isn't shown here.
		if info, err := de.Info(); err == nil && !de.IsDir() {
			fmt.Fprintf(h, "%d %d\x00", info.Size(), info.ModTime().UnixNano())
		}
	}
	return fmt.Sprintf("%x", h.Sum64())
}
