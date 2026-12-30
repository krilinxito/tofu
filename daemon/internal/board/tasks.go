package board

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

var taskMu sync.Mutex

// VerifyResult is returned by Complete (tofu tasks done, ADR 0031 / ADR 0033).
type VerifyResult struct {
	Passed      bool            `json:"passed"`
	Card        Card            `json:"card"`
	Command     string          `json:"command,omitempty"`
	Attempts    int             `json:"attempts,omitempty"`
	MaxAttempts int             `json:"max_attempts,omitempty"`
	Tail        string          `json:"tail,omitempty"`
	Gate        *DiffGateReport `json:"gate,omitempty"`
}

func parseList(v string) []string {
	v = strings.Trim(strings.TrimSpace(v), "[]")
	if v == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.Trim(strings.TrimSpace(p), `"'`)
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Ready lists todo cards whose depends_on prerequisites are all done.
func Ready(root, role string) ([]Card, error) {
	cards, err := List(root)
	if err != nil {
		return nil, err
	}
	statusByID := make(map[string]string, len(cards))
	for _, c := range cards {
		statusByID[c.ID] = c.Status
	}
	role = strings.ToLower(strings.TrimSpace(role))
	out := []Card{}
	for _, c := range cards {
		if c.Status != Todo {
			continue
		}
		if role != "" && c.Role != "" && !strings.EqualFold(c.Role, role) {
			continue
		}
		ready := true
		for _, dep := range c.DependsOn {
			if statusByID[dep] != Done {
				ready = false
				break
			}
		}
		if ready {
			out = append(out, c)
		}
	}
	return out, nil
}

// Claim atomically locks a ready todo card for an agent/role, transitioning it
// to doing. base is the commit its checkout is on (Head), "" outside git.
func Claim(root, id, owner, sessionID, branch, base string) (Card, error) {
	taskMu.Lock()
	defer taskMu.Unlock()

	cards, err := List(root)
	if err != nil {
		return Card{}, err
	}
	statusByID := make(map[string]string, len(cards))
	var target *Card
	for i := range cards {
		statusByID[cards[i].ID] = cards[i].Status
		if cards[i].ID == id {
			target = &cards[i]
		}
	}
	if target == nil {
		return Card{}, fmt.Errorf("%w: no task %s", errs.NotFound, id)
	}
	if target.Status != Todo {
		return Card{}, fmt.Errorf("%w: task %s is %s (owned by %q), not todo", errs.Conflict, id, target.Status, target.Owner)
	}
	for _, dep := range target.DependsOn {
		if statusByID[dep] != Done {
			return Card{}, fmt.Errorf("%w: task %s waits on %s (%s)", errs.Conflict, id, dep, statusByID[dep])
		}
	}
	return Update(root, id, target.ETag, func(c *Card) {
		c.Status = Doing
		c.Owner = strings.TrimSpace(owner)
		if sessionID != "" {
			c.Session = sessionID
		}
		if branch != "" {
			c.Branch = branch
		}
		c.BlockedReason, c.Base = "", base
	})
}

// Block marks a task as blocked with a concise reason so workers move on instead of looping.
func Block(root, id, reason string) (Card, error) {
	taskMu.Lock()
	defer taskMu.Unlock()

	r := strings.TrimSpace(reason)
	if r == "" {
		r = "blocked"
	}
	return Update(root, id, "", func(c *Card) {
		c.Status = Blocked
		c.BlockedReason = r
	})
}

// Complete runs the mechanical Scope/Slop Gate (against optional role owns) and
// the optional Verification Gate (card.VerifyCmd or fallbackVerifyCmd) inside cwd
// before marking the task done. On failure it increments Attempts and returns the
// compact last ~40 lines of command output.
func Complete(ctx context.Context, root, cwd, id, fallbackVerifyCmd string, fallbackMaxAttempts int, note string) (VerifyResult, error) {
	return CompleteWithScope(ctx, root, cwd, id, fallbackVerifyCmd, fallbackMaxAttempts, "", note)
}

func CompleteWithScope(ctx context.Context, root, cwd, id, fallbackVerifyCmd string, fallbackMaxAttempts int, owns, note string) (VerifyResult, error) {
	return CompleteTask(ctx, root, cwd, id, fallbackVerifyCmd, fallbackMaxAttempts, owns, note, DoneOpts{})
}

// DoneOpts are the rules about the work itself, beyond the gates (ADR 0047).
type DoneOpts struct {
	NoChanges  bool // the agent says the task needed no file changes
	MustCommit bool // work in a tofu/* worktree must be committed first
}

func CompleteTask(ctx context.Context, root, cwd, id, fallbackVerifyCmd string, fallbackMaxAttempts int, owns, note string, o DoneOpts) (VerifyResult, error) {
	c, err := Get(root, id)
	if err != nil {
		return VerifyResult{}, err
	}
	cmdStr := strings.TrimSpace(c.VerifyCmd)
	if cmdStr == "" {
		cmdStr = strings.TrimSpace(fallbackVerifyCmd)
	}
	maxAtt := c.MaxAttempts
	if maxAtt <= 0 {
		maxAtt = fallbackMaxAttempts
	}
	if maxAtt <= 0 {
		maxAtt = 3
	}
	workDir := cwd
	if workDir == "" {
		workDir = root
	}

	// 0. The work must be here: a passing test run says nothing about code that
	// is still on a worker's branch. These refusals are not failed attempts.
	if err := checkWork(ctx, workDir, c, o); err != nil {
		return VerifyResult{}, err
	}
	if o.NoChanges {
		note = strings.TrimSpace(note + "\n(Marked as needing no file changes.)")
	}

	// 1. Mechanical Scope & Anti-Slop Diff Gate (Lauren Tan "Code over Prose").
	gate := CheckDiffGate(ctx, workDir, owns)
	var gatePtr *DiffGateReport
	if len(gate.Files) > 0 || len(gate.HardIssues) > 0 || len(gate.Warnings) > 0 {
		gatePtr = &gate
	}
	if len(gate.HardIssues) > 0 {
		taskMu.Lock()
		defer taskMu.Unlock()
		saved, err := Update(root, id, "", func(fresh *Card) {
			fresh.Attempts++
			fresh.MaxAttempts = maxAtt
			if fresh.Attempts >= maxAtt {
				fresh.Status = Blocked
				fresh.BlockedReason = fmt.Sprintf("Failed scope/slop gate (%d/%d attempts): %s", fresh.Attempts, maxAtt, gate.HardIssues[0])
			}
		})
		if err != nil {
			return VerifyResult{}, err
		}
		return VerifyResult{
			Passed:      false,
			Card:        saved,
			Command:     "scope/slop gate",
			Attempts:    saved.Attempts,
			MaxAttempts: maxAtt,
			Tail:        strings.Join(gate.HardIssues, "\n"),
			Gate:        gatePtr,
		}, nil
	}

	// 2. Deterministic .tofu/checks/ Suite (enabled automatically by default, ADR 0038).
	if suite, cerr := RunChecks(ctx, root, workDir, ""); cerr != nil {
		return VerifyResult{}, cerr
	} else if !suite.Passed {
		failedName, failedTail := suite.FailureSummary()
		taskMu.Lock()
		defer taskMu.Unlock()
		saved, err := Update(root, id, "", func(fresh *Card) {
			fresh.Attempts++
			fresh.MaxAttempts = maxAtt
			if fresh.Attempts >= maxAtt {
				fresh.Status = Blocked
				fresh.BlockedReason = fmt.Sprintf("Failed check %s (%d/%d attempts)", failedName, fresh.Attempts, maxAtt)
			}
		})
		if err != nil {
			return VerifyResult{}, err
		}
		return VerifyResult{
			Passed:      false,
			Card:        saved,
			Command:     ".tofu/checks/" + failedName,
			Attempts:    saved.Attempts,
			MaxAttempts: maxAtt,
			Tail:        failedTail,
			Gate:        gatePtr,
		}, nil
	}

	// 3. Card or Factory Verification Command Gate.
	if cmdStr != "" {
		ok, tail := runVerify(ctx, workDir, cmdStr)
		if !ok {
			taskMu.Lock()
			defer taskMu.Unlock()
			saved, err := Update(root, id, "", func(fresh *Card) {
				fresh.Attempts++
				fresh.MaxAttempts = maxAtt
				if fresh.Attempts >= maxAtt {
					fresh.Status = Blocked
					fresh.BlockedReason = fmt.Sprintf("Failed verify gate `%s` (%d/%d attempts)", cmdStr, fresh.Attempts, maxAtt)
				}
			})
			if err != nil {
				return VerifyResult{}, err
			}
			return VerifyResult{
				Passed:      false,
				Card:        saved,
				Command:     cmdStr,
				Attempts:    saved.Attempts,
				MaxAttempts: maxAtt,
				Tail:        tail,
				Gate:        gatePtr,
			}, nil
		}
	}

	taskMu.Lock()
	defer taskMu.Unlock()
	saved, err := Update(root, id, "", func(fresh *Card) {
		fresh.Status = Done
		fresh.BlockedReason = ""
		if n := strings.TrimSpace(note); n != "" {
			if fresh.Body != "" {
				fresh.Body += "\n\n"
			}
			fresh.Body += "Done note: " + n
		}
	})
	if err != nil {
		return VerifyResult{}, err
	}
	return VerifyResult{Passed: true, Card: saved, Command: cmdStr, Attempts: saved.Attempts, MaxAttempts: maxAtt, Gate: gatePtr}, nil
}

const maxVerifyOutputBytes = 256 * 1024

// cappedTailBuffer retains at most the last maxVerifyOutputBytes written to it
// so noisy verification commands cannot exhaust daemon memory.
type cappedTailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *cappedTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= maxVerifyOutputBytes {
		b.buf = append(b.buf[:0], p[len(p)-maxVerifyOutputBytes:]...)
		return len(p), nil
	}
	if excess := len(b.buf) + len(p) - maxVerifyOutputBytes; excess > 0 {
		copy(b.buf, b.buf[excess:])
		b.buf = b.buf[:len(b.buf)-excess]
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *cappedTailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(bytes.Clone(b.buf))
}

func runVerify(ctx context.Context, cwd, cmdStr string) (bool, string) {
	tctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(tctx, "cmd", "/C", cmdStr)
	} else {
		cmd = exec.CommandContext(tctx, "sh", "-c", cmdStr)
	}
	cmd.Dir = cwd
	cmd.WaitDelay = 3 * time.Second
	var buf cappedTailBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return err == nil, tailLines(buf.String(), 40, 3500)
}

func tailLines(s string, maxLines, maxChars int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxChars {
		out = out[len(out)-maxChars:]
	}
	return out
}
