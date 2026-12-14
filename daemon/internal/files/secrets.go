package files

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Secret files (§12 S6) are never sent as they are. A client gets their
// lines without the values, asks for one value at a time, and changes one
// value at a time, so editing a key never puts the others on a screen.

// SecretFile is a secret file without its secrets.
type SecretFile struct {
	ETag     string       `json:"etag"`
	Editable bool         `json:"editable"` // a list of KEY=value
	Binary   bool         `json:"binary,omitempty"`
	Lines    []SecretLine `json:"lines"`
}

// SecretLine is one line, or several if a value spans them.
type SecretLine struct {
	ID int `json:"id"`
	// Kind is "value" (a named value), "hidden" (something else that could
	// be secret) or "text" (a comment or empty line, shown as it is).
	Kind  string `json:"kind"`
	Key   string `json:"key,omitempty"`
	Text  string `json:"text,omitempty"`
	Off   bool   `json:"off,omitempty"`   // commented out
	Empty bool   `json:"empty,omitempty"` // has no value yet
}

// SecretChange sets, removes or (without Line) adds a value. Values are
// exactly what the file has after the "=", quotes included.
type SecretChange struct {
	Line   *int   `json:"line"`
	Key    string `json:"key"`
	Value  string `json:"value"`
	Remove bool   `json:"remove"`
}

const maxSecret = 1 << 20

// part is a piece of the file; together they are the whole of it.
type part struct {
	SecretLine
	from, to   int // the piece, with its line ending
	vfrom, vto int // the value in it
}

func readSecret(root, rel string) (string, []byte, error) {
	p, err := editable(root, rel)
	if err != nil {
		return "", nil, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", nil, err
	}
	if !IsSecret(p) || !st.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%w: not a secret file", errs.BadRequest)
	}
	if st.Size() > maxSecret {
		return "", nil, fmt.Errorf("%w: too large", errs.BadRequest)
	}
	b, err := os.ReadFile(p)
	return p, b, err
}

// Secrets returns a secret file with its values left out.
func Secrets(root, rel string) (SecretFile, error) {
	p, b, err := readSecret(root, rel)
	if err != nil {
		return SecretFile{}, err
	}
	return masked(p, b), nil
}

func masked(p string, b []byte) SecretFile {
	f := SecretFile{ETag: ETag(b), Lines: []SecretLine{}}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		f.Binary = true
		return f
	}
	f.Editable = isEnv(p)
	for _, x := range split(p, string(b)) {
		f.Lines = append(f.Lines, x.SecretLine)
	}
	return f
}

// Reveal returns one value, or one hidden line.
func Reveal(root, rel, ifMatch string, line int) (string, error) {
	p, b, err := readSecret(root, rel)
	if err != nil {
		return "", err
	}
	if ETag(b) != ifMatch {
		return "", fmt.Errorf("%w: the file changed on the device", errs.Conflict)
	}
	ps := split(p, string(b))
	if line < 0 || line >= len(ps) || masked(p, b).Binary {
		return "", fmt.Errorf("%w: no such line", errs.BadRequest)
	}
	return string(b[ps[line].vfrom:ps[line].vto]), nil
}

// ChangeSecret applies one change and returns the new file, masked.
func ChangeSecret(root, rel, ifMatch string, c SecretChange) (SecretFile, error) {
	p, _, err := readSecret(root, rel)
	if err != nil {
		return SecretFile{}, err
	}
	writing.Lock()
	defer writing.Unlock()
	b, err := current(p, ifMatch)
	if err != nil {
		return SecretFile{}, err
	}
	if f := masked(p, b); !f.Editable {
		return SecretFile{}, fmt.Errorf("%w: only .env files can be edited", errs.BadRequest)
	}
	next, err := change(p, string(b), c)
	if err != nil {
		return SecretFile{}, err
	}
	if err := replace(p, []byte(next)); err != nil {
		return SecretFile{}, err
	}
	return masked(p, []byte(next)), nil
}

var keyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

func change(p, s string, c SecretChange) (string, error) {
	before := split(p, s)
	value := strings.TrimSpace(c.Value)
	var next string
	at, count := 0, len(before)
	if c.Line == nil {
		if !keyRe.MatchString(c.Key) {
			return "", fmt.Errorf("%w: a name has letters, digits and _", errs.BadRequest)
		}
		eol := "\n"
		if i := strings.IndexByte(s, '\n'); i > 0 && s[i-1] == '\r' {
			eol = "\r\n"
		}
		next = s
		if s != "" && !strings.HasSuffix(s, "\n") {
			next += eol
		}
		next += c.Key + "=" + value + eol
		at, count = len(before), len(before)+1
	} else {
		at = *c.Line
		if at < 0 || at >= len(before) || before[at].Kind != "value" {
			return "", fmt.Errorf("%w: no such value", errs.BadRequest)
		}
		x := before[at]
		if c.Remove {
			return s[:x.from] + s[x.to:], nil
		}
		c.Key = x.Key
		next = s[:x.vfrom] + value + s[x.vto:]
	}
	// An unclosed quote or a line break would swallow or add other lines:
	// read the result back, and refuse it unless only this value changed.
	after := split(p, next)
	ok := len(after) == count && after[at].Kind == "value" && after[at].Key == c.Key && next[after[at].vfrom:after[at].vto] == value
	for i := 0; ok && i < count; i++ {
		ok = i == at || next[after[i].vfrom:after[i].vto] == s[before[i].vfrom:before[i].vto]
	}
	if !ok {
		return "", fmt.Errorf("%w: that value would break the file; does it need quotes?", errs.BadRequest)
	}
	return next, nil
}

func isEnv(p string) bool { return strings.HasPrefix(strings.ToLower(filepath.Base(p)), ".env") }

var (
	envRe  = regexp.MustCompile(`^([ \t]*(#[# \t]*)?(?:export[ \t]+)?)([A-Za-z_][A-Za-z0-9_.-]*)([ \t]*=[ \t]*)`)
	pemRe  = regexp.MustCompile(`^-----BEGIN ([A-Z0-9 ]+)-----`)
	longRe = regexp.MustCompile(`[A-Za-z0-9_+/=.-]{20,}`)
)

// token reports whether a comment holds something that looks like a key
// rather than words: long, with letters and digits.
func token(s string) bool {
	for _, w := range longRe.FindAllString(s, -1) {
		if strings.ContainsAny(w, "0123456789") && strings.ContainsFunc(w, unicode.IsLetter) {
			return true
		}
	}
	return false
}

// split cuts a secret file into its lines and values.
func split(p, s string) []part {
	var out []part
	env := isEnv(p)
	for at := 0; at < len(s); {
		x := part{from: at}
		end, next := lineEnd(s, at)
		line := s[at:end]
		x.vfrom, x.vto = at, end
		m := envRe.FindStringSubmatchIndex(line)
		switch pem := pemRe.FindStringSubmatch(line); {
		case env && m != nil:
			x.Kind, x.Key, x.Off = "value", line[m[6]:m[7]], m[4] >= 0
			x.vfrom = at + m[1]
			if !x.Off {
				if e := closing(s, x.vfrom); e > end {
					end, next = lineEnd(s, e)
				}
			}
			x.vto = x.vfrom + len(strings.TrimRight(s[x.vfrom:end], " \t"))
			x.Empty = x.vto == x.vfrom
		case pem != nil:
			x.Kind, x.Key = "value", pem[1]
			if i := strings.Index(s[at:], "-----END "+pem[1]+"-----"); i >= 0 {
				end, next = lineEnd(s, at+i)
			}
			x.vto = end
		case strings.TrimSpace(line) == "", strings.HasPrefix(strings.TrimSpace(line), "#") && !token(line):
			x.Kind, x.Text = "text", line
		default:
			x.Kind = "hidden"
		}
		x.to, x.ID = next, len(out)
		out = append(out, x)
		at = next
	}
	return out
}

// lineEnd returns where the line containing i ends and the next one starts.
func lineEnd(s string, i int) (end, next int) {
	n := strings.IndexByte(s[i:], '\n')
	if n < 0 {
		return len(s), len(s)
	}
	end, next = i+n, i+n+1
	if end > i && s[end-1] == '\r' {
		end--
	}
	return end, next
}

// closing returns the position of the quote that closes the one at i, or -1
// if there's no quote at i or nothing closes it.
func closing(s string, i int) int {
	if i >= len(s) || strings.IndexByte("\"'`", s[i]) < 0 {
		return -1
	}
	for j := i + 1; j < len(s); j++ {
		if s[j] == '\\' && s[i] == '"' {
			j++
		} else if s[j] == s[i] {
			return j
		}
	}
	return -1
}
