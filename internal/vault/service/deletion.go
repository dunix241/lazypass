package service

import (
	"context"
	"errors"
	"slices"

	"lazypass/internal/vault"
)

type DeleteScope uint8

const (
	DeleteEntryScope DeleteScope = iota
	RemoveFolderScope
	RemoveCollectionScope
	DeleteTreeScope
	DeletePlannedScope
)

// PreparedDeletion binds execution to the target and native plan that were
// prepared for confirmation. Its mutable path/plan data is not exposed.
type PreparedDeletion struct {
	node  vault.Node
	plan  *vault.DeletePlan
	scope DeleteScope
}

func (d PreparedDeletion) Scope() DeleteScope { return d.scope }
func (d PreparedDeletion) Counts() (containers, entries int) {
	if d.plan != nil {
		return d.plan.Containers, d.plan.Entries
	}
	return 0, 0
}

func (s Service) PrepareDeletion(ctx context.Context, node vault.Node, recursive bool) (PreparedDeletion, error) {
	if err := ctx.Err(); err != nil {
		return PreparedDeletion{}, err
	}
	p, err := s.provider()
	if err != nil {
		return PreparedDeletion{}, err
	}
	if !p.Capabilities().Delete {
		return PreparedDeletion{}, vault.ErrUnsupported
	}
	if node.Protected || len(node.Path) == 0 || node.Path.Validate() != nil || node.Kind > vault.EntryNode {
		return PreparedDeletion{}, vault.ErrInvalidPath
	}
	node.Path = slices.Clone(node.Path)
	ctx = vault.WithExpectedScope(ctx, node.ObjectScope)
	d := PreparedDeletion{node: node, scope: DeleteEntryScope}
	if node.Kind == vault.EntryNode {
		return d, nil
	}
	behavior := vault.DeleteBehavior{}
	if native, ok := p.(vault.DeleteBehaviorProvider); ok {
		behavior = native.DeleteBehavior(node.Path)
	}
	if !recursive {
		if !s.Operations().RemoveFolder {
			return PreparedDeletion{}, vault.ErrUnsupported
		}
		d.scope = RemoveFolderScope
		if behavior.Collection {
			d.scope = RemoveCollectionScope
		}
		return d, nil
	}
	d.scope = DeleteTreeScope
	if s.SupportsPlannedDelete() {
		plan, err := s.PlanDelete(ctx, node.Path)
		if err == nil {
			d.plan = &plan
			d.scope = DeletePlannedScope
			return d, nil
		}
		if !errors.Is(err, vault.ErrUnsupported) || behavior.RequirePlan {
			return PreparedDeletion{}, err
		}
	} else if behavior.RequirePlan {
		return PreparedDeletion{}, vault.ErrUnsupported
	}
	if !s.Operations().DeleteFolder {
		return PreparedDeletion{}, vault.ErrUnsupported
	}
	return d, nil
}

func (s Service) DeletePrepared(ctx context.Context, deletion PreparedDeletion) error {
	ctx = vault.WithExpectedScope(ctx, deletion.node.ObjectScope)
	if deletion.node.Kind == vault.FolderNode {
		if _, err := s.resolveNode(ctx, deletion.node); err != nil {
			return err
		}
	}
	if deletion.plan != nil {
		return s.ExecuteDelete(ctx, *deletion.plan)
	}
	if deletion.scope == RemoveFolderScope || deletion.scope == RemoveCollectionScope {
		return s.RemoveFolder(ctx, deletion.node.Path)
	}
	return s.Delete(ctx, deletion.node)
}
