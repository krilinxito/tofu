package project

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	maxTransferFiles   = 20_000
	maxTransferBytes   = 200 << 20 // 200 MB uncompressed total
	transferBundleName = ".tofu-transfer.bundle"
)

var transferSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"target":       true,
	".venv":        true,
	"__pycache__":  true,
}

// ExportSummary describes what ExportArchive packed into a transfer archive.
type ExportSummary struct {
	Files          int   `json:"files"`
	Bytes          int64 `json:"bytes"`
	SkippedSecrets int   `json:"skipped_secrets"`
	HasGitBundle   bool  `json:"has_git_bundle"`
}

// ImportResult describes the project created by ImportArchive.
type ImportResult struct {
	Project     store.Project `json:"project"`
	Files       int           `json:"files"`
	RestoredGit bool          `json:"restored_git"`
}

// ExportArchive writes a .tar.gz archive of the project at root to w.
// Build artifacts, .git, symlinks/reparse points, and secret/credential files
// are skipped. If root is a git repository with at least one commit, a git
// bundle is included as .tofu-transfer.bundle so history can be restored safely.
func ExportArchive(ctx context.Context, root string, w io.Writer) (ExportSummary, error) {
	var summary ExportSummary
	root, err := NormalizeRoot(root)
	if err != nil {
		return summary, err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)

	var entryCount int
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == root {
			return nil
		}

		relOS, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		name := d.Name()

		// Always skip symlinks and Windows reparse points (junctions).
		if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if transferSkipDirs[name] || isTofuSkippedRel(rel) {
				return filepath.SkipDir
			}
			// Double-check with Lstat in case DirEntry missed a reparse point.
			fi, err := os.Lstat(p)
			if err != nil {
				return err
			}
			if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return filepath.SkipDir
			}
			if entryCount >= maxTransferFiles {
				return fmt.Errorf("%w: archive exceeds %d entries", errs.BadRequest, maxTransferFiles)
			}
			entryCount++
			hdr := &tar.Header{
				Typeflag: tar.TypeDir,
				Name:     rel + "/",
				Mode:     0o755,
				ModTime:  fi.ModTime(),
			}
			return tw.WriteHeader(hdr)
		}

		if name == ".DS_Store" || name == ".git" || rel == transferBundleName || isTofuSkippedRel(rel) {
			return nil
		}
		if files.IsSecret(name) || files.IsCredential(p) {
			summary.SkippedSecrets++
			return nil
		}

		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !fi.Mode().IsRegular() {
			return nil
		}

		if entryCount >= maxTransferFiles {
			return fmt.Errorf("%w: archive exceeds %d entries", errs.BadRequest, maxTransferFiles)
		}
		if summary.Bytes+fi.Size() > maxTransferBytes {
			return fmt.Errorf("%w: archive exceeds %d bytes uncompressed limit", errs.BadRequest, maxTransferBytes)
		}

		mode := int64(0o644)
		if fi.Mode()&0o111 != 0 {
			mode = 0o755
		}
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     rel,
			Size:     fi.Size(),
			Mode:     mode,
			ModTime:  fi.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if err := copyFileToTar(ctx, tw, p, fi.Size()); err != nil {
			return err
		}
		entryCount++
		summary.Files++
		summary.Bytes += fi.Size()
		return nil
	})
	if err != nil {
		_ = tw.Close()
		_ = gz.Close()
		return summary, err
	}

	// Include a git bundle if root is a git repository with at least one commit.
	if hasGitCommit(ctx, root) {
		bundleSize, err := appendGitBundle(ctx, tw, root, maxTransferBytes-summary.Bytes)
		if err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return summary, err
		}
		summary.HasGitBundle = true
		summary.Bytes += bundleSize
	}

	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return summary, err
	}
	if err := gz.Close(); err != nil {
		return summary, err
	}
	return summary, nil
}

func isTofuSkippedRel(rel string) bool {
	return rel == ".tofu/worktrees" ||
		strings.HasPrefix(rel, ".tofu/worktrees/") ||
		rel == ".tofu/attachments" ||
		strings.HasPrefix(rel, ".tofu/attachments/")
}

func copyFileToTar(ctx context.Context, tw *tar.Writer, filePath string, expectedSize int64) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	n, err := io.Copy(tw, io.LimitReader(f, expectedSize))
	if err != nil {
		return err
	}
	if n != expectedSize {
		return fmt.Errorf("file size changed while archiving %s", filepath.Base(filePath))
	}
	return nil
}

func hasGitCommit(ctx context.Context, root string) bool {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return false
	}
	out, err := gitRun(ctx, root, "rev-list", "--all", "--max-count=1")
	return err == nil && strings.TrimSpace(out) != ""
}

func appendGitBundle(ctx context.Context, tw *tar.Writer, root string, remainingBytes int64) (int64, error) {
	tmpDir, err := os.MkdirTemp("", "tofu-bundle-*")
	if err != nil {
		return 0, fmt.Errorf("create temp dir for git bundle: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	bundlePath := filepath.Join(tmpDir, "repo.bundle")
	defer os.Remove(bundlePath)

	if _, err := gitRun(ctx, root, "bundle", "create", bundlePath, "--all"); err != nil {
		return 0, fmt.Errorf("create git bundle: %w", err)
	}
	fi, err := os.Stat(bundlePath)
	if err != nil {
		return 0, err
	}
	if fi.Size() > remainingBytes {
		return 0, fmt.Errorf("%w: git bundle exceeds archive size limit", errs.BadRequest)
	}
	hdr := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     transferBundleName,
		Size:     fi.Size(),
		Mode:     0o644,
		ModTime:  fi.ModTime(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return 0, err
	}
	if err := copyFileToTar(ctx, tw, bundlePath, fi.Size()); err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// ImportArchive safely extracts a .tar.gz archive into home/folderName,
// restores git history if .tofu-transfer.bundle is present, and registers
// the project with m.
func ImportArchive(ctx context.Context, m *Manager, home, folderName, displayName string, r io.Reader) (ImportResult, error) {
	var res ImportResult
	if m == nil {
		return res, fmt.Errorf("%w: project manager is required", errs.BadRequest)
	}
	if strings.TrimSpace(home) == "" {
		return res, fmt.Errorf("%w: home folder is required", errs.BadRequest)
	}
	home, err := NormalizeRoot(home)
	if err != nil {
		return res, err
	}

	targetDir, err := resolveImportTarget(home, folderName)
	if err != nil {
		return res, err
	}

	// Refuse if target already exists and is non-empty (or not a directory).
	createdDir := false
	firstCreated := ""
	st, err := os.Lstat(targetDir)
	switch {
	case err == nil:
		if st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return res, fmt.Errorf("%w: target path cannot be a symlink", errs.Forbidden)
		}
		if !st.IsDir() {
			return res, fmt.Errorf("%w: %s already exists and is not a folder", errs.Conflict, targetDir)
		}
		entries, err := os.ReadDir(targetDir)
		if err != nil {
			return res, err
		}
		if len(entries) > 0 {
			return res, fmt.Errorf("%w: target folder %s is not empty", errs.Conflict, targetDir)
		}
	case errors.Is(err, os.ErrNotExist):
		createdDir = true
		firstCreated = firstMissingAncestor(home, targetDir)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return res, fmt.Errorf("create target folder: %w", err)
		}
	default:
		return res, err
	}

	cleanup := func() {
		if createdDir {
			if firstCreated != "" && withinDir(home, firstCreated) && !samePath(home, firstCreated) {
				_ = removeAllWritable(firstCreated)
			} else {
				_ = removeAllWritable(targetDir)
			}
			return
		}
		if entries, err := os.ReadDir(targetDir); err == nil {
			for _, e := range entries {
				_ = removeAllWritable(filepath.Join(targetDir, e.Name()))
			}
		}
	}

	fileCount, hasBundle, err := extractArchive(ctx, targetDir, r)
	if err != nil {
		cleanup()
		return res, err
	}

	restoredGit := false
	if hasBundle {
		if err := restoreGitBundle(ctx, targetDir); err != nil {
			cleanup()
			return res, err
		}
		restoredGit = true
	}

	slug := ""
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		if config.ValidSlug(trimmed) {
			slug = trimmed
		} else {
			slug = Slugify(trimmed)
		}
	}

	proj, err := m.Add(ctx, targetDir, slug)
	if err != nil {
		cleanup()
		return res, err
	}

	res = ImportResult{
		Project:     proj,
		Files:       fileCount,
		RestoredGit: restoredGit,
	}
	return res, nil
}

// resolveImportTarget validates that folderName is a safe relative path inside
// home (no .., no absolute path, no drive prefix, no hidden segments, no
// Windows reserved names, and no symlinks/junctions escaping home).
func resolveImportTarget(home, folderName string) (string, error) {
	if folderName == "" {
		return "", fmt.Errorf("%w: folder name is required", errs.BadRequest)
	}
	if strings.ContainsRune(folderName, 0) {
		return "", fmt.Errorf("%w: invalid folder name", errs.BadRequest)
	}
	if strings.HasPrefix(folderName, "/") || strings.HasPrefix(folderName, `\`) ||
		filepath.VolumeName(folderName) != "" || strings.Contains(folderName, ":") {
		return "", fmt.Errorf("%w: folder name must be relative to home", errs.BadRequest)
	}

	normalized := strings.ReplaceAll(folderName, `\`, "/")
	segments := strings.Split(normalized, "/")
	if len(segments) == 0 {
		return "", fmt.Errorf("%w: folder name is required", errs.BadRequest)
	}
	for _, seg := range segments {
		if err := ValidFolderName(seg); err != nil {
			return "", err
		}
	}

	cur := home
	for i, seg := range segments {
		next := filepath.Join(cur, seg)
		fi, err := os.Lstat(next)
		if err == nil {
			if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return "", fmt.Errorf("%w: symlinks and junctions are not allowed in target path", errs.Forbidden)
			}
			if i < len(segments)-1 && !fi.IsDir() {
				return "", fmt.Errorf("%w: parent path %q is not a folder", errs.Conflict, seg)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		cur = next
	}

	target := filepath.Clean(cur)
	if !withinDir(home, target) || samePath(home, target) {
		return "", fmt.Errorf("%w: target escapes home folder", errs.Forbidden)
	}
	return target, nil
}

func firstMissingAncestor(home, target string) string {
	rel, err := filepath.Rel(home, target)
	if err != nil {
		return target
	}
	cur := home
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		if _, err := os.Lstat(cur); errors.Is(err, os.ErrNotExist) {
			return cur
		}
	}
	return target
}

func extractArchive(ctx context.Context, targetDir string, r io.Reader) (fileCount int, hasBundle bool, err error) {
	// Cap compressed bytes read to defend against gzip bombs.
	limitedIn := io.LimitReader(r, maxTransferBytes+(16<<20)+1)
	gz, err := gzip.NewReader(limitedIn)
	if err != nil {
		return 0, false, fmt.Errorf("%w: invalid gzip archive: %v", errs.BadRequest, err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var entryCount int
	var totalBytes int64

	for {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, false, fmt.Errorf("%w: invalid tar archive: %v", errs.BadRequest, err)
		}

		entryCount++
		if entryCount > maxTransferFiles {
			return 0, false, fmt.Errorf("%w: archive exceeds %d entries", errs.BadRequest, maxTransferFiles)
		}

		var isDir bool
		switch hdr.Typeflag {
		case tar.TypeDir:
			isDir = true
		case tar.TypeReg, tar.TypeRegA:
			isDir = false
		case tar.TypeSymlink, tar.TypeLink:
			return 0, false, fmt.Errorf("%w: symlinks and hardlinks are not allowed in archive", errs.BadRequest)
		default:
			return 0, false, fmt.Errorf("%w: unsupported tar entry type %q", errs.BadRequest, hdr.Typeflag)
		}

		cleanRel, skip, err := validateTarEntryPath(hdr.Name, isDir)
		if err != nil {
			return 0, false, err
		}
		if skip {
			continue
		}

		dest := filepath.Join(targetDir, filepath.FromSlash(cleanRel))
		if !withinDir(targetDir, dest) || samePath(targetDir, dest) {
			return 0, false, fmt.Errorf("%w: archive entry escapes target folder", errs.BadRequest)
		}

		if isDir {
			if err := ensureNoSymlinkPath(targetDir, dest); err != nil {
				return 0, false, err
			}
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return 0, false, err
			}
			continue
		}

		if hdr.Size < 0 {
			return 0, false, fmt.Errorf("%w: negative file size in archive", errs.BadRequest)
		}
		if totalBytes+hdr.Size > maxTransferBytes {
			return 0, false, fmt.Errorf("%w: archive exceeds %d bytes uncompressed limit", errs.BadRequest, maxTransferBytes)
		}

		parentDir := filepath.Dir(dest)
		if err := ensureNoSymlinkPath(targetDir, parentDir); err != nil {
			return 0, false, err
		}
		if err := os.MkdirAll(parentDir, 0o755); err != nil {
			return 0, false, err
		}
		if err := ensureNoSymlinkPath(targetDir, dest); err != nil {
			return 0, false, err
		}

		mode := os.FileMode(0o644)
		if hdr.Mode&0o111 != 0 {
			mode = 0o755
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
		if err != nil {
			return 0, false, fmt.Errorf("%w: cannot create %s: %v", errs.BadRequest, cleanRel, err)
		}
		remaining := maxTransferBytes - totalBytes
		n, copyErr := io.Copy(out, io.LimitReader(tr, remaining+1))
		closeErr := out.Close()
		if copyErr != nil {
			return 0, false, fmt.Errorf("extract %s: %w", cleanRel, copyErr)
		}
		if closeErr != nil {
			return 0, false, fmt.Errorf("close %s: %w", cleanRel, closeErr)
		}
		if n > remaining {
			return 0, false, fmt.Errorf("%w: archive exceeds %d bytes uncompressed limit", errs.BadRequest, maxTransferBytes)
		}
		totalBytes += n

		if cleanRel == transferBundleName {
			hasBundle = true
		} else {
			fileCount++
		}
	}
	return fileCount, hasBundle, nil
}

func validateTarEntryPath(raw string, isDir bool) (cleanRel string, skip bool, err error) {
	bad := func(why string) error {
		return fmt.Errorf("%w: archive entry %q %s", errs.BadRequest, raw, why)
	}
	if raw == "" || strings.ContainsRune(raw, 0) {
		return "", false, bad("is invalid")
	}
	if strings.HasPrefix(raw, "/") {
		return "", false, bad("must be relative")
	}
	if strings.Contains(raw, `\`) {
		return "", false, bad("cannot contain backslashes")
	}
	if strings.Contains(raw, ":") {
		return "", false, bad("cannot contain drive prefix or colon")
	}

	trimmed := raw
	if isDir {
		trimmed = strings.TrimSuffix(trimmed, "/")
		if trimmed == "" || trimmed == "." {
			return "", true, nil
		}
	} else if strings.HasSuffix(trimmed, "/") {
		return "", false, bad("has trailing slash on regular file")
	}

	parts := strings.Split(trimmed, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", false, bad("contains invalid path segment")
		}
		if strings.EqualFold(seg, ".git") {
			return "", false, bad("cannot write into .git")
		}
		if strings.ContainsAny(seg, `<>:"|?*`) {
			return "", false, bad("contains forbidden characters")
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", false, bad("cannot end with dot or space")
		}
		for _, r := range seg {
			if r < 32 {
				return "", false, bad("contains control characters")
			}
		}
		base := strings.ToUpper(strings.SplitN(seg, ".", 2)[0])
		if reservedNames[base] {
			return "", false, bad("uses a Windows reserved device name")
		}
	}

	cleanRel = path.Join(parts...)
	if !isDir && (files.IsSecret(cleanRel) || files.IsCredential(cleanRel)) {
		return "", false, bad("is a secret or credential file")
	}
	return cleanRel, false, nil
}

func ensureNoSymlinkPath(root, target string) error {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return fmt.Errorf("%w: invalid path", errs.BadRequest)
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err == nil {
			if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return fmt.Errorf("%w: symlink encountered during extraction", errs.Forbidden)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func restoreGitBundle(ctx context.Context, targetDir string) error {
	bundlePath := filepath.Join(targetDir, transferBundleName)
	tmpDir, err := os.MkdirTemp(filepath.Dir(targetDir), ".tofu-import-*")
	if err != nil {
		return fmt.Errorf("create temp dir for git restore: %w", err)
	}
	defer removeAllWritable(tmpDir)

	tmpGit := filepath.Join(tmpDir, "repo")
	cmd := exec.CommandContext(ctx, "git", "clone", "--quiet", bundlePath, tmpGit)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "MSYS_NO_PATHCONV=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git clone bundle: %v %s", err, strings.TrimSpace(string(out)))
	}

	srcGit := filepath.Join(tmpGit, ".git")
	dstGit := filepath.Join(targetDir, ".git")
	if err := moveDir(srcGit, dstGit); err != nil {
		return fmt.Errorf("move restored .git: %w", err)
	}
	if err := os.Remove(bundlePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove transfer bundle: %w", err)
	}
	// Remove the temporary bundle remote so it doesn't point at a deleted file.
	_, _ = gitRun(ctx, targetDir, "remote", "remove", "origin")
	return nil
}

func moveDir(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-device or lock fallback: copy recursively then remove src.
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		outPath := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(outPath, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(outPath, data, 0o644)
	})
	if err != nil {
		return err
	}
	return removeAllWritable(src)
}

func removeAllWritable(root string) error {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		_ = os.Chmod(p, 0o700)
		return nil
	})
	return os.RemoveAll(root)
}

func withinDir(root, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func gitRun(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "MSYS_NO_PATHCONV=1")
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("%w: git isn't installed", errs.Conflict)
		}
		return s, fmt.Errorf("git %s: %s", args[0], s)
	}
	return s, nil
}
