package session

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Blueprints are saved team architectures (ADR 0025): roles, who reports to
// whom, their instructions and where they sit in the graph. No goal, no
// project and no policy: whether Claude tasks need approval is chosen each
// time a session starts.

const maxBlueprintName = 80

// TidyBlueprint checks a blueprint and drops what it doesn't keep.
func TidyBlueprint(b *store.Blueprint) error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" || utf8.RuneCountInString(b.Name) > maxBlueprintName {
		return fmt.Errorf("%w: a blueprint needs a name of up to %d characters", errs.BadRequest, maxBlueprintName)
	}
	if err := CheckTeam(&b.Team); err != nil {
		return err
	}
	b.Team.ClaudeAuto, b.Team.Blueprint, b.Team.Temporary = false, "", false
	for i := range b.Team.Members {
		b.Team.Members[i].Brief = "" // built again from the instructions
	}
	return nil
}

// Blueprints lists this device's blueprints.
func (r *Registry) Blueprints(ctx context.Context) ([]store.Blueprint, error) {
	return r.d.Store.ListBlueprints(ctx)
}

// SaveBlueprint stores a new blueprint (id "") or replaces one.
func (r *Registry) SaveBlueprint(ctx context.Context, id string, b store.Blueprint) (store.Blueprint, error) {
	if err := TidyBlueprint(&b); err != nil {
		return b, err
	}
	now := r.d.Now()
	if id == "" {
		b.ID, b.CreatedAt = NewULID(now), now.Unix()
	} else {
		old, err := r.d.Store.GetBlueprint(ctx, id)
		if err != nil {
			return b, fmt.Errorf("%w: no blueprint %s", errs.NotFound, id)
		}
		b.ID, b.CreatedAt = old.ID, old.CreatedAt
	}
	b.UpdatedAt, b.Source = now.Unix(), "device"
	return b, r.d.Store.PutBlueprint(ctx, b)
}

// DeleteBlueprint forgets one of this device's blueprints.
func (r *Registry) DeleteBlueprint(ctx context.Context, id string) error {
	if err := r.d.Store.DeleteBlueprint(ctx, id); err != nil {
		return fmt.Errorf("%w: no blueprint %s", errs.NotFound, id)
	}
	return nil
}
