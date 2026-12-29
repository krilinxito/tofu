package session

import (
	"errors"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestTempTeamApprovalAndDisband(t *testing.T) {
	r, f, _, _ := setup(t)
	bp, err := r.SaveBlueprint(ctx, "", store.Blueprint{
		Name: "PR Review",
		Team: store.Team{
			Members: []store.Member{
				{Role: store.Orchestrator, Kind: "claude"},
				{Role: "worker", Kind: "agy", Note: "Runs checks"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Start a solo session; coding agents receive TOFU_TEAM_KEY automatically.
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	solo := v.Agents[0]
	key := keyOf(t, f, solo)
	if key == "" {
		t.Fatal("expected TOFU_TEAM_KEY on solo coding agent")
	}

	// Default TeamAutoStart is off: StartTeam blocks waiting for user approval.
	resCh := make(chan StartTeamResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := r.StartTeam(ctx, solo.ID, key, bp.Name, "Need parallel review", 5*time.Second)
		if err != nil {
			errCh <- err
			return
		}
		resCh <- res
	}()

	// Wait until the pending request shows up on the session view.
	var pending *TeamRequest
	for range 100 {
		cur, err := r.Get(ctx, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		if cur.TeamRequest != nil && cur.TeamRequest.State == TeamReqPending {
			pending = cur.TeamRequest
			if cur.Agents[0].Approvals != 1 {
				t.Fatalf("Approvals = %d, want 1", cur.Agents[0].Approvals)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pending == nil {
		t.Fatal("pending team request never appeared")
	}

	// Approve from the user's client.
	approvedView, err := r.ApproveTeamStart(ctx, v.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if approvedView.Team == nil || !approvedView.Team.Temporary || approvedView.Team.Blueprint != "PR Review" {
		t.Fatalf("unexpected team after approve: %+v", approvedView.Team)
	}
	if approvedView.Team.ClaudeAuto {
		t.Fatal("temporary team must keep ClaudeAuto false")
	}
	if approvedView.TeamRequest != nil {
		t.Fatalf("pending request should be cleared, got %+v", approvedView.TeamRequest)
	}

	select {
	case err := <-errCh:
		t.Fatal(err)
	case res := <-resCh:
		if res.State != TeamReqApproved || res.Blueprint != "PR Review" {
			t.Fatalf("StartTeam result = %+v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("StartTeam did not unblock after approve")
	}

	// Delegate a task to the temporary worker, then disband.
	if _, err := r.Ask(ctx, solo.ID, key, "worker", "Check the diff"); err != nil {
		t.Fatalf("Ask on temporary team failed: %v", err)
	}
	if err := r.DisbandTeam(ctx, solo.ID, key); err != nil {
		t.Fatalf("DisbandTeam failed: %v", err)
	}
	after, err := r.Get(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Team != nil {
		t.Fatalf("expected team cleared after disband, got %+v", after.Team)
	}
	for _, a := range after.Agents {
		if a.ID == solo.ID {
			if a.EndedAt != 0 || a.Role != "" {
				t.Fatalf("main agent should stay live and solo: %+v", a)
			}
		} else if a.EndedAt == 0 {
			t.Fatalf("temporary worker %s should have been stopped", a.ID)
		}
	}
}

func TestTempTeamDeclinedAndAutoStart(t *testing.T) {
	r, f, _, _ := setup(t)
	if _, err := r.SaveBlueprint(ctx, "", store.Blueprint{
		Name: "Quick Check",
		Team: store.Team{
			Members: []store.Member{
				{Role: store.Orchestrator, Kind: "agy"},
				{Role: "tester", Kind: "agy"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "agy"})
	if err != nil {
		t.Fatal(err)
	}
	solo := v.Agents[0]
	key := keyOf(t, f, solo)

	// 1. Decline flow.
	resCh := make(chan StartTeamResult, 1)
	go func() {
		res, _ := r.StartTeam(ctx, solo.ID, key, "quick check", "", 5*time.Second)
		resCh <- res
	}()
	for range 100 {
		cur, _ := r.Get(ctx, v.ID)
		if cur.TeamRequest != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := r.ApproveTeamStart(ctx, v.ID, false); err != nil {
		t.Fatal(err)
	}
	if res := <-resCh; res.State != TeamReqRefused {
		t.Fatalf("declined state = %q, want refused", res.State)
	}
	cur, _ := r.Get(ctx, v.ID)
	if cur.Team != nil {
		t.Fatalf("session should remain solo after decline")
	}

	// 2. Auto-start enabled: activates immediately without blocking.
	r.d.TeamAutoStart = func() bool { return true }
	res, err := r.StartTeam(ctx, solo.ID, key, "Quick Check", "", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.State != TeamReqApproved {
		t.Fatalf("auto-start state = %q, want approved", res.State)
	}
	cur, _ = r.Get(ctx, v.ID)
	if cur.Team == nil || !cur.Team.Temporary {
		t.Fatalf("expected temporary team active, got %+v", cur.Team)
	}

	// 3. Permanent teams cannot be disbanded.
	perm, err := r.Create(ctx, CreateOpts{Project: "proj", Team: team(false)})
	if err != nil {
		t.Fatal(err)
	}
	permKey := keyOf(t, f, perm.Agents[0])
	if err := r.DisbandTeam(ctx, perm.Agents[0].ID, permKey); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("permanent DisbandTeam err = %v, want Forbidden", err)
	}
}

func TestComposeTeamValidationApprovalDeclineAutoStartAndAddRoles(t *testing.T) {
	r, f, _, _ := setup(t)
	// Simulate a machine with only claude installed (no agy/codex/opencode).
	r.d.Commands = map[string]string{"claude": "claude", "shell": ""}

	v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	solo := v.Agents[0]
	key := keyOf(t, f, solo)

	// 1. Strictly refuse uninstalled local kind with helpful installed list.
	_, err = r.ComposeTeam(ctx, solo.ID, key, ComposeTeamOpts{
		Reason: "Try agy",
		Roles:  []ComposeRole{{Role: "frontend", Kind: "agy"}},
	})
	if !errors.Is(err, errs.BadRequest) {
		t.Fatalf("expected BadRequest for uninstalled kind, got %v", err)
	}

	// 2. Decline keeps session Solo.
	decCh := make(chan StartTeamResult, 1)
	go func() {
		res, _ := r.ComposeTeam(ctx, solo.ID, key, ComposeTeamOpts{
			Name:   "UI + API",
			Reason: "Split frontend and backend",
			Roles: []ComposeRole{{
				Role:         "frontend",
				Kind:         "claude",
				Model:        "sonnet",
				Owns:         "web/",
				Skills:       []string{"unslop-ui"},
				Instructions: "Minimalist Hobonichi design, no pill soup.",
			}},
			Timeout: 5 * time.Second,
		})
		decCh <- res
	}()
	for range 100 {
		cur, _ := r.Get(ctx, v.ID)
		if cur.TeamRequest != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := r.ApproveTeamStart(ctx, v.ID, false); err != nil {
		t.Fatal(err)
	}
	if res := <-decCh; res.State != TeamReqRefused {
		t.Fatalf("declined state = %q, want refused", res.State)
	}
	if cur, _ := r.Get(ctx, v.ID); cur.Team != nil {
		t.Fatalf("expected solo after decline, got %+v", cur.Team)
	}

	// 3. Approve upgrades Solo -> Orchestra with skills & natural instructions in brief.
	maxLoops := 2
	appCh := make(chan StartTeamResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := r.ComposeTeam(ctx, solo.ID, key, ComposeTeamOpts{
			Name:           "Split Build",
			Reason:         "Parallel frontend and backend",
			MaxReviewLoops: &maxLoops,
			Roles: []ComposeRole{
				{
					Role:         "Frontend UI",
					Model:        "sonnet",
					Owns:         "web/",
					Skills:       []string{"unslop-ui"},
					Instructions: "Minimalist Hobonichi UI.\nKeep components tiny.",
				},
				{
					Role:         "backend",
					Model:        "opus",
					Effort:       "high",
					Owns:         "daemon/",
					Fresh:        true,
					Note:         "Strict Go API and tests",
					Instructions: "Write table-driven tests for every handler.",
				},
			},
			Timeout: 5 * time.Second,
		})
		if err != nil {
			errCh <- err
			return
		}
		appCh <- res
	}()
	var pending *TeamRequest
	for range 100 {
		cur, _ := r.Get(ctx, v.ID)
		if cur.TeamRequest != nil && cur.TeamRequest.State == TeamReqPending {
			pending = cur.TeamRequest
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pending == nil {
		t.Fatal("pending compose team request never appeared")
	}
	approvedView, err := r.ApproveTeamStart(ctx, v.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errCh:
		t.Fatal(err)
	case res := <-appCh:
		if res.State != TeamReqApproved {
			t.Fatalf("state = %q, want approved", res.State)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ComposeTeam did not unblock")
	}
	if approvedView.Team == nil || !approvedView.Team.Temporary || approvedView.Team.EffectiveMaxReviewLoops() != 2 {
		t.Fatalf("unexpected team: %+v", approvedView.Team)
	}
	fe, ok := approvedView.Team.Member("frontend-ui")
	if !ok {
		t.Fatalf("expected sanitized role frontend-ui, members=%+v", approvedView.Team.Members)
	}
	if fe.Kind != "claude" || len(fe.Skills) != 1 || fe.Skills[0] != "unslop-ui" {
		t.Fatalf("unexpected frontend-ui member: %+v", fe)
	}
	if fe.Note != "Minimalist Hobonichi UI." {
		t.Fatalf("derived note = %q, want first line of instructions", fe.Note)
	}
	if !containsAll(fe.Brief, "unslop-ui", "web/", "Keep components tiny.") {
		t.Fatalf("brief missing skills/owns/instructions: %q", fe.Brief)
	}

	// 4. Auto-start + adding a role mid-session to an existing Orchestra.
	r.d.TeamAutoStart = func() bool { return true }
	added, err := r.ComposeTeam(ctx, solo.ID, key, ComposeTeamOpts{
		Reason: "Add QA reviewer",
		Roles:  []ComposeRole{{Role: "qa", Model: "haiku", Instructions: "Verify edge cases."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if added.State != TeamReqApproved {
		t.Fatalf("auto-start add role state = %q, want approved", added.State)
	}
	after, _ := r.Get(ctx, v.ID)
	if _, ok := after.Team.Member("qa"); !ok {
		t.Fatalf("expected qa role added, members=%+v", after.Team.Members)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		found := false
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
