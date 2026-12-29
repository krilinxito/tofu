package board

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const (
	checksDirName      = "checks"
	defaultCheckSec    = 120
	maxCheckSec        = 600
	maxCheckScriptSize = 128 * 1024
)

var (
	checkNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}\.(sh|ps1|py|js|mjs)$`)
	checkTimeoutRe = regexp.MustCompile(`(?i)tofu:timeout\s*=\s*(\d+)`)
)

// CheckInfo describes one deterministic verification script in <project>/.tofu/checks/ (ADR 0038).
type CheckInfo struct {
	Name       string `json:"name"`
	Ext        string `json:"ext"`
	TimeoutSec int    `json:"timeout_sec"`
	Body       string `json:"body,omitempty"`
}

// CheckResult is the outcome of running one deterministic check script.
type CheckResult struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	Tail       string `json:"tail,omitempty"`
}

// CheckSuiteReport summarizes running the project's .tofu/checks/ suite.
type CheckSuiteReport struct {
	Passed     bool          `json:"passed"`
	DurationMs int64         `json:"duration_ms"`
	Checks     []CheckResult `json:"checks"`
	At         int64         `json:"at,omitempty"`
}

var (
	latestChecksMu sync.RWMutex
	latestChecks   = map[string]CheckSuiteReport{}
)

func recordLatestChecks(root string, rep CheckSuiteReport) {
	key := filepath.Clean(root)
	latestChecksMu.Lock()
	latestChecks[key] = rep
	latestChecksMu.Unlock()
}

// LatestChecks returns the most recent RunChecks report for root in this daemon
// run, if any (used by deterministic zero-token Catch-Up, ADR 0039).
func LatestChecks(root string) (CheckSuiteReport, bool) {
	key := filepath.Clean(root)
	latestChecksMu.RLock()
	rep, ok := latestChecks[key]
	latestChecksMu.RUnlock()
	return rep, ok
}

// FailureSummary returns a concise agent-friendly summary of the first failed check.
func (r CheckSuiteReport) FailureSummary() (name string, tail string) {
	for _, c := range r.Checks {
		if !c.Passed {
			hdr := fmt.Sprintf("Check %s failed (exit %d, %dms)", c.Name, c.ExitCode, c.DurationMs)
			if c.Tail != "" {
				return c.Name, hdr + ":\n" + c.Tail
			}
			return c.Name, hdr
		}
	}
	return "", ""
}

func validateCheckName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if !checkNameRe.MatchString(n) || strings.Contains(n, "..") {
		return "", fmt.Errorf("%w: check name %q must end in .sh, .ps1, .py, .js, or .mjs (no paths)", errs.BadRequest, name)
	}
	return n, nil
}

func checksDirSafe(root string, create bool) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	tofuDir := filepath.Join(root, ".tofu")
	dir := filepath.Join(tofuDir, checksDirName)
	for _, p := range []string{tofuDir, dir} {
		if st, err := os.Lstat(p); err == nil {
			if isLinkOrIrregular(st.Mode()) {
				return "", fmt.Errorf("%w: refusing symlink or junction %s", errs.Forbidden, p)
			}
			if !st.IsDir() {
				return "", fmt.Errorf("%w: %s is not a directory", errs.BadRequest, p)
			}
			realP, err := filepath.EvalSymlinks(p)
			if err != nil {
				return "", err
			}
			rel, err := filepath.Rel(realRoot, realP)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("%w: refusing path outside project root %s", errs.Forbidden, p)
			}
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if create {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func checkFilePath(root, name string, create bool) (string, string, error) {
	clean, err := validateCheckName(name)
	if err != nil {
		return "", "", err
	}
	dir, err := checksDirSafe(root, create)
	if err != nil {
		return "", "", err
	}
	p := filepath.Join(dir, clean)
	if st, err := os.Lstat(p); err == nil && isLinkOrIrregular(st.Mode()) {
		return "", "", fmt.Errorf("%w: refusing symlink check %s", errs.Forbidden, clean)
	}
	return clean, p, nil
}

func parseCheckTimeout(raw []byte) int {
	sec := defaultCheckSec
	if env := strings.TrimSpace(os.Getenv("TOFU_CHECK_TIMEOUT")); env != "" {
		if v, err := strconv.Atoi(env); err == nil && v > 0 {
			sec = v
		}
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for i := 0; i < len(lines) && i < 10; i++ {
		if m := checkTimeoutRe.FindStringSubmatch(lines[i]); len(m) == 2 {
			if v, err := strconv.Atoi(m[1]); err == nil && v > 0 {
				sec = v
				break
			}
		}
	}
	if sec < 5 {
		sec = 5
	}
	if sec > maxCheckSec {
		sec = maxCheckSec
	}
	return sec
}

// ListChecks returns all valid deterministic check scripts in <root>/.tofu/checks/,
// sorted lexicographically. Missing directory returns an empty slice and nil error.
func ListChecks(root string) ([]CheckInfo, error) {
	dir, err := checksDirSafe(root, false)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []CheckInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []CheckInfo{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		if _, err := validateCheckName(name); err != nil {
			continue
		}
		full := filepath.Join(dir, name)
		st, err := os.Lstat(full)
		if err != nil || isLinkOrIrregular(st.Mode()) || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: refusing symlink or non-regular check %s", errs.Forbidden, name)
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		out = append(out, CheckInfo{
			Name:       name,
			Ext:        strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."),
			TimeoutSec: parseCheckTimeout(raw),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// GetCheck reads one check script including its body.
func GetCheck(root, name string) (CheckInfo, error) {
	clean, p, err := checkFilePath(root, name, false)
	if err != nil {
		return CheckInfo{}, err
	}
	raw, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return CheckInfo{}, fmt.Errorf("%w: check %s not found", errs.NotFound, clean)
	}
	if err != nil {
		return CheckInfo{}, err
	}
	return CheckInfo{
		Name:       clean,
		Ext:        strings.TrimPrefix(strings.ToLower(filepath.Ext(clean)), "."),
		TimeoutSec: parseCheckTimeout(raw),
		Body:       string(raw),
	}, nil
}

// WriteCheck creates or updates a check script inside <root>/.tofu/checks/.
func WriteCheck(root, name, body string) (CheckInfo, error) {
	if len(body) > maxCheckScriptSize {
		return CheckInfo{}, fmt.Errorf("%w: check script too large (%d bytes max)", errs.BadRequest, maxCheckScriptSize)
	}
	clean, p, err := checkFilePath(root, name, true)
	if err != nil {
		return CheckInfo{}, err
	}
	// Normalize to LF for cross-platform shell scripts.
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	if !strings.HasSuffix(norm, "\n") {
		norm += "\n"
	}
	mode := os.FileMode(0o755)
	if err := os.WriteFile(p, []byte(norm), mode); err != nil {
		return CheckInfo{}, err
	}
	return CheckInfo{
		Name:       clean,
		Ext:        strings.TrimPrefix(strings.ToLower(filepath.Ext(clean)), "."),
		TimeoutSec: parseCheckTimeout([]byte(norm)),
		Body:       norm,
	}, nil
}

// DeleteCheck removes a check script from <root>/.tofu/checks/.
func DeleteCheck(root, name string) error {
	clean, p, err := checkFilePath(root, name, false)
	if err != nil {
		return err
	}
	if err := os.Remove(p); os.IsNotExist(err) {
		return fmt.Errorf("%w: check %s not found", errs.NotFound, clean)
	} else if err != nil {
		return err
	}
	return nil
}

// RunChecks executes all scripts in <root>/.tofu/checks/ (or a single named
// script when onlyName != "") inside workDir (falling back to root).
// If .tofu/checks/ does not exist or has no scripts, it succeeds cleanly with
// 0 checks (zero-config default, ADR 0038).
func RunChecks(ctx context.Context, root, workDir, onlyName string) (CheckSuiteReport, error) {
	if workDir == "" {
		workDir = root
	}
	// Prefer scripts inside workDir/.tofu/checks/ if present (e.g. a worktree
	// modifying or adding checks); fall back to root/.tofu/checks/.
	scriptRoot := root
	if workDir != root {
		if st, err := os.Lstat(filepath.Join(workDir, ".tofu", checksDirName)); err == nil && st.IsDir() {
			scriptRoot = workDir
		}
	}

	checks, err := ListChecks(scriptRoot)
	if err != nil {
		return CheckSuiteReport{}, err
	}
	if onlyName != "" {
		clean, err := validateCheckName(onlyName)
		if err != nil {
			// Allow omitting extension if unambiguous (e.g. "01-tests" -> "01-tests.sh").
			var matched []CheckInfo
			for _, c := range checks {
				if c.Name == onlyName || strings.TrimSuffix(c.Name, filepath.Ext(c.Name)) == onlyName {
					matched = append(matched, c)
				}
			}
			if len(matched) == 1 {
				checks = matched
			} else if len(matched) == 0 {
				return CheckSuiteReport{}, fmt.Errorf("%w: check %q not found", errs.NotFound, onlyName)
			} else {
				return CheckSuiteReport{}, err
			}
		} else {
			var matched []CheckInfo
			for _, c := range checks {
				if c.Name == clean {
					matched = append(matched, c)
				}
			}
			if len(matched) == 0 {
				return CheckSuiteReport{}, fmt.Errorf("%w: check %q not found", errs.NotFound, clean)
			}
			checks = matched
		}
	}

	suiteStart := time.Now()
	report := CheckSuiteReport{Passed: true, Checks: make([]CheckResult, 0, len(checks))}
	if len(checks) == 0 {
		return report, nil
	}

	dir, err := checksDirSafe(scriptRoot, false)
	if err != nil {
		return CheckSuiteReport{}, err
	}

	for _, c := range checks {
		scriptPath := filepath.Join(dir, c.Name)
		res := runOneCheck(ctx, scriptRoot, workDir, c, scriptPath)
		report.Checks = append(report.Checks, res)
		if !res.Passed {
			report.Passed = false
		}
	}
	report.DurationMs = time.Since(suiteStart).Milliseconds()
	report.At = time.Now().Unix()
	if onlyName == "" {
		recordLatestChecks(root, report)
	}
	return report, nil
}

func runOneCheck(ctx context.Context, root, workDir string, c CheckInfo, scriptPath string) CheckResult {
	start := time.Now()
	timeout := time.Duration(c.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = defaultCheckSec * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd, err := buildCheckCmd(tctx, c.Ext, scriptPath)
	if err != nil {
		return CheckResult{
			Name:       c.Name,
			Passed:     false,
			ExitCode:   127,
			DurationMs: time.Since(start).Milliseconds(),
			Tail:       err.Error(),
		}
	}
	cmd.Dir = workDir
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = append(os.Environ(),
		"MSYS_NO_PATHCONV=1",
		"TOFU_PROJECT_ROOT="+root,
		"TOFU_CHECK_CWD="+workDir,
	)

	var buf cappedTailBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		exitCode = 1
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			exitCode = 124
		}
	}
	tail := tailLines(buf.String(), 40, 3500)
	if errors.Is(tctx.Err(), context.DeadlineExceeded) {
		if tail != "" {
			tail += "\n"
		}
		tail += fmt.Sprintf("check timed out after %ds", c.TimeoutSec)
	}
	return CheckResult{
		Name:       c.Name,
		Passed:     runErr == nil,
		ExitCode:   exitCode,
		DurationMs: time.Since(start).Milliseconds(),
		Tail:       tail,
	}
}

func buildCheckCmd(ctx context.Context, ext, scriptPath string) (*exec.Cmd, error) {
	switch ext {
	case "sh":
		sh := resolveBash()
		if sh == "" {
			return nil, errors.New("no bash/sh interpreter found in PATH")
		}
		return exec.CommandContext(ctx, sh, filepath.ToSlash(scriptPath)), nil
	case "ps1":
		if runtime.GOOS == "windows" {
			return exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptPath), nil
		}
		return exec.CommandContext(ctx, "pwsh", "-NoProfile", "-File", scriptPath), nil
	case "py":
		py := resolvePython()
		if py == "" {
			return nil, errors.New("no python interpreter found in PATH")
		}
		return exec.CommandContext(ctx, py, scriptPath), nil
	case "js", "mjs":
		if _, err := exec.LookPath("node"); err != nil {
			return nil, errors.New("node not found in PATH")
		}
		return exec.CommandContext(ctx, "node", scriptPath), nil
	default:
		return nil, fmt.Errorf("unsupported check extension .%s", ext)
	}
}

func resolveBash() string {
	if runtime.GOOS == "windows" {
		for _, p := range []string{
			`C:\Program Files\Git\bin\bash.exe`,
			`C:\Program Files\Git\usr\bin\bash.exe`,
			`C:\Program Files (x86)\Git\bin\bash.exe`,
		} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	for _, name := range []string{"bash", "sh"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func resolvePython() string {
	order := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		order = []string{"python", "python3"}
	}
	for _, name := range order {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// RunShellCommand executes a single shell command (used by Script-First &
// Wake-Gate crons, ADR 0038) inside workDir and returns exit code, duration,
// and compact tail output.
func RunShellCommand(ctx context.Context, workDir, cmdStr string, timeout time.Duration) (exitCode int, durationMs int64, tail string, err error) {
	if timeout <= 0 {
		timeout = defaultCheckSec * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		if bash := resolveBash(); bash != "" {
			cmd = exec.CommandContext(tctx, bash, "-lc", cmdStr)
		} else {
			cmd = exec.CommandContext(tctx, "cmd", "/C", cmdStr)
		}
	} else {
		cmd = exec.CommandContext(tctx, "sh", "-c", cmdStr)
	}
	cmd.Dir = workDir
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	var buf cappedTailBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	runErr := cmd.Run()
	durationMs = time.Since(start).Milliseconds()
	tail = tailLines(buf.String(), 40, 3500)
	if runErr != nil {
		exitCode = 1
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			exitCode = 124
		}
		return exitCode, durationMs, tail, runErr
	}
	return 0, durationMs, tail, nil
}
