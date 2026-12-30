package board

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func TestTaskGraphAndVerifyGate(t *testing.T) {
	root := t.TempDir()
	c1, err := Create(root, "c1", Card{Title: "Add schema", Role: "coder", Created: "2026-12-22"})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := Create(root, "c2", Card{
		Title:     "Wire UI",
		Role:      "coder",
		DependsOn: []string{c1.ID},
		VerifyCmd: "exit 1",
		Created:   "2026-12-22",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Only c1 is ready initially because c2 depends on c1.
	ready, err := Ready(root, "coder")
	if err != nil || len(ready) != 1 || ready[0].ID != c1.ID {
		t.Fatalf("ready initial: %+v %v", ready, err)
	}
	if _, err := Claim(root, c2.ID, "coder-1", "s1", "", ""); !errors.Is(err, errs.Conflict) {
		t.Fatalf("expected dependency conflict, got %v", err)
	}

	// Claim c1 atomically; second claim conflicts.
	claimed, err := Claim(root, c1.ID, "coder-1", "s1", "tofu/c1", "")
	if err != nil || claimed.Status != Doing || claimed.Owner != "coder-1" {
		t.Fatalf("claim c1: %+v %v", claimed, err)
	}
	if _, err := Claim(root, c1.ID, "coder-2", "s1", "", ""); !errors.Is(err, errs.Conflict) {
		t.Fatalf("expected double-claim conflict, got %v", err)
	}

	// Complete c1 with a passing verify command.
	res1, err := Complete(context.Background(), root, root, c1.ID, "echo ok", 3, "schema ready")
	if err != nil || !res1.Passed || res1.Card.Status != Done || !strings.Contains(res1.Card.Body, "schema ready") {
		t.Fatalf("complete c1: %+v %v", res1, err)
	}

	// Now c2 becomes ready!
	ready, err = Ready(root, "coder")
	if err != nil || len(ready) != 1 || ready[0].ID != c2.ID {
		t.Fatalf("ready after c1 done: %+v %v", ready, err)
	}
	if _, err := Claim(root, c2.ID, "coder-1", "s1", "", ""); err != nil {
		t.Fatal(err)
	}

	// Failing verify gate refuses to mark done and increments attempts.
	res2, err := Complete(context.Background(), root, root, c2.ID, "", 2, "")
	if err != nil || res2.Passed || res2.Card.Status != Doing || res2.Attempts != 1 || res2.MaxAttempts != 2 {
		t.Fatalf("expected failed verify gate: %+v %v", res2, err)
	}

	// Block c2 cleanly.
	blocked, err := Block(root, c2.ID, "flaky test")
	if err != nil || blocked.Status != Blocked || blocked.BlockedReason != "flaky test" {
		t.Fatalf("block c2: %+v %v", blocked, err)
	}
}
