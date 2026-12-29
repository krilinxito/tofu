package session

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/agent"
)

const (
	acpMaxInlineImageBytes = 4 << 20  // 4 MiB max inline base64 image block
	acpMaxInlineAudioBytes = 6 << 20  // 6 MiB max inline base64 audio block
	acpMaxInlineTextBytes  = 40 << 10 // 40 KiB max inline embedded text resource
)

// acpAttachMentionRe matches single-segment attachment mentions produced by Tofu
// (`@.tofu/attachments/<filename>`) while ignoring normal repo `@path` mentions.
var acpAttachMentionRe = regexp.MustCompile(`(?:^|[\s(\[])@(\.tofu/attachments/[A-Za-z0-9._-]+)`)

var acpAudioMime = map[string]string{
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".m4a":  "audio/mp4",
	".webm": "audio/webm",
}

var acpTextMime = map[string]string{
	".txt":      "text/plain",
	".md":       "text/markdown",
	".markdown": "text/markdown",
	".csv":      "text/csv",
	".tsv":      "text/tab-separated-values",
	".json":     "application/json",
	".jsonl":    "application/x-ndjson",
	".yaml":     "text/yaml",
	".yml":      "text/yaml",
	".toml":     "text/plain",
	".xml":      "application/xml",
	".ini":      "text/plain",
	".conf":     "text/plain",
	".log":      "text/plain",
	".sql":      "text/plain",
	".graphql":  "text/plain",
	".ts":       "text/typescript",
	".tsx":      "text/typescript",
	".js":       "text/javascript",
	".jsx":      "text/javascript",
	".mjs":      "text/javascript",
	".cjs":      "text/javascript",
	".py":       "text/x-python",
	".go":       "text/x-go",
	".rs":       "text/x-rust",
	".java":     "text/x-java",
	".kt":       "text/plain",
	".c":        "text/x-c",
	".h":        "text/x-c",
	".cpp":      "text/x-c++",
	".hpp":      "text/x-c++",
	".cs":       "text/plain",
	".rb":       "text/plain",
	".php":      "text/plain",
	".swift":    "text/plain",
	".lua":      "text/plain",
	".luau":     "text/plain",
	".svelte":   "text/plain",
	".vue":      "text/plain",
	".css":      "text/css",
	".scss":     "text/plain",
	".diff":     "text/x-diff",
	".patch":    "text/x-diff",
	".proto":    "text/plain",
}

type acpPromptPayload struct {
	Blocks     []acp.ContentBlock
	ImagePaths []string
	FileCount  int
}

// buildACPPromptBlocks expands `@.tofu/attachments/<filename>` tokens in a user
// message into native ACP content blocks (image, audio, embedded text resource)
// gated by the server's advertised PromptCapabilities, while keeping heavy
// binaries and oversized files on disk with a concise path+size hint.
//
// Regular repository `@src/...` mentions are intentionally left untouched so
// large repo files are not blindly stuffed into prompt context.
func buildACPPromptBlocks(cwd, text string, caps acp.AgentCapabilities) acpPromptPayload {
	out := acpPromptPayload{
		Blocks: []acp.ContentBlock{{Type: "text", Text: text}},
	}
	if cwd == "" || !strings.Contains(text, "@.tofu/attachments/") {
		return out
	}

	matches := acpAttachMentionRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return out
	}

	cwdAbs, err := filepath.Abs(cwd)
	if err != nil {
		return out
	}
	cwdAbs = filepath.Clean(cwdAbs)
	if !isPlainDir(filepath.Join(cwdAbs, ".tofu")) || !isPlainDir(filepath.Join(cwdAbs, ".tofu", "attachments")) {
		return out
	}
	cwdReal, err := filepath.EvalSymlinks(cwdAbs)
	if err != nil {
		return out
	}
	root, err := os.OpenRoot(cwdAbs)
	if err != nil {
		return out
	}
	defer root.Close()

	seen := map[string]bool{}
	var extraBlocks []acp.ContentBlock
	var diskHints []string

	for _, m := range matches {
		rel := m[1] // ".tofu/attachments/<name>"
		if seen[rel] {
			continue
		}
		seen[rel] = true

		name := strings.TrimPrefix(rel, ".tofu/attachments/")
		if name == "" || name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
			continue
		}

		absPath := filepath.Join(cwdAbs, ".tofu", "attachments", name)
		fi, err := os.Lstat(absPath)
		if err != nil || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !fi.Mode().IsRegular() {
			continue
		}
		// Defense in depth: confirm resolved path stays inside cwdReal.
		if realFile, err := filepath.EvalSymlinks(absPath); err != nil {
			continue
		} else if relCheck, err := filepath.Rel(cwdReal, realFile); err != nil || !filepath.IsLocal(relCheck) {
			continue
		}

		size := fi.Size()
		if size <= 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))

		// 1. Images (png, jpg, jpeg, gif, webp)
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" || ext == ".webp" {
			head, ok := readPrefixFromRoot(root, filepath.Join(".tofu", "attachments", name), 512)
			if !ok {
				continue
			}
			mime := http.DetectContentType(head)
			if !agent.ShowableImage(mime) {
				continue
			}
			out.ImagePaths = append(out.ImagePaths, absPath)
			if caps.SupportsImage() && size <= acpMaxInlineImageBytes {
				if data, ok := readExactFromRoot(root, filepath.Join(".tofu", "attachments", name), acpMaxInlineImageBytes); ok {
					extraBlocks = append(extraBlocks, acp.ContentBlock{
						Type:     "image",
						Data:     base64.StdEncoding.EncodeToString(data),
						MimeType: mime,
					})
					continue
				}
			}
			diskHints = append(diskHints, fmt.Sprintf("[Attached image on disk: %s (%s)]", rel, humanBytes(size)))
			continue
		}

		// 2. Audio (mp3, wav, ogg, m4a, webm)
		if audioMime, isAudio := acpAudioMime[ext]; isAudio {
			out.FileCount++
			if caps.SupportsAudio() && size <= acpMaxInlineAudioBytes {
				if data, ok := readExactFromRoot(root, filepath.Join(".tofu", "attachments", name), acpMaxInlineAudioBytes); ok {
					extraBlocks = append(extraBlocks, acp.ContentBlock{
						Type:     "audio",
						Data:     base64.StdEncoding.EncodeToString(data),
						MimeType: audioMime,
					})
					continue
				}
			}
			diskHints = append(diskHints, fmt.Sprintf("[Attached audio on disk: %s (%s)]", rel, humanBytes(size)))
			continue
		}

		// 3. Small UTF-8 text / code / config / log / markdown / CSV / JSON
		if textMime, isText := acpTextMime[ext]; isText {
			out.FileCount++
			if caps.SupportsEmbeddedContext() && size <= acpMaxInlineTextBytes {
				if data, ok := readExactFromRoot(root, filepath.Join(".tofu", "attachments", name), acpMaxInlineTextBytes); ok &&
					bytes.IndexByte(data, 0) < 0 && utf8.Valid(data) {
					extraBlocks = append(extraBlocks, acp.ContentBlock{
						Type: "resource",
						Resource: &acp.EmbeddedResource{
							URI:      pathToFileURI(absPath),
							MimeType: textMime,
							Text:     string(data),
						},
					})
					continue
				}
			}
			diskHints = append(diskHints, fmt.Sprintf("[Attached file on disk: %s (%s)]", rel, humanBytes(size)))
			continue
		}

		// 4. Heavy / binary documents (PDF, DOCX, XLSX, PPTX, etc.) — stay on disk.
		out.FileCount++
		diskHints = append(diskHints, fmt.Sprintf("[Attached file on disk: %s (%s)]", rel, humanBytes(size)))
	}

	if len(diskHints) > 0 {
		out.Blocks[0].Text = text + "\n" + strings.Join(diskHints, "\n")
	}
	if len(extraBlocks) > 0 {
		out.Blocks = append(out.Blocks, extraBlocks...)
	}
	return out
}

func isPlainDir(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil {
		return false
	}
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 && fi.IsDir()
}

func readPrefixFromRoot(root *os.Root, rel string, n int64) ([]byte, bool) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, n))
	return b, err == nil && len(b) > 0
}

func readExactFromRoot(root *os.Root, rel string, maxBytes int64) ([]byte, bool) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(b)) > maxBytes || len(b) == 0 {
		return nil, false
	}
	return b, true
}

func pathToFileURI(absPath string) string {
	slashed := filepath.ToSlash(filepath.Clean(absPath))
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		kb := float64(n) / 1024
		if kb < 10 {
			return fmt.Sprintf("%.1f KB", kb)
		}
		return fmt.Sprintf("%.0f KB", kb)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}
