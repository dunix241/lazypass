package service

import (
	"context"
	"slices"

	"lazypass/internal/vault"
)

func (s Service) SupportsRename() bool {
	return s.Operations().Rename
}

func (s Service) Rename(ctx context.Context, node vault.Node, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := s.provider()
	if err != nil {
		return err
	}
	renamer, ok := p.(vault.Renamer)
	if !ok {
		return vault.ErrUnsupported
	}
	if node.Protected || len(node.Path) == 0 || node.Path.Validate() != nil || node.Kind > vault.EntryNode || (vault.Path{name}).Validate() != nil {
		return vault.ErrInvalidPath
	}
	node.Path = slices.Clone(node.Path)
	ctx = vault.WithExpectedScope(ctx, node.ObjectScope)
	node, err = s.resolveNode(ctx, node)
	if err != nil {
		return err
	}
	err = renamer.Rename(ctx, node, name)
	if vault.MutationCompleted(err) {
		s.Types.forget(node)
	}
	return err
}

func (s Service) SupportsPlannedDelete() bool {
	return s.Operations().PlannedDelete
}

func (s Service) plannedDeleter(ctx context.Context, path vault.Path) (vault.PlannedDeleter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, err := s.provider()
	if err != nil {
		return nil, err
	}
	if !p.Capabilities().Delete {
		return nil, vault.ErrUnsupported
	}
	planner, ok := p.(vault.PlannedDeleter)
	if !ok {
		return nil, vault.ErrUnsupported
	}
	if len(path) == 0 || path.Validate() != nil {
		return nil, vault.ErrInvalidPath
	}
	return planner, nil
}

func (s Service) PlanDelete(ctx context.Context, path vault.Path) (vault.DeletePlan, error) {
	planner, err := s.plannedDeleter(ctx, path)
	if err != nil {
		return vault.DeletePlan{}, err
	}
	plan, err := planner.PlanDelete(ctx, slices.Clone(path))
	plan.Target = slices.Clone(plan.Target)
	return plan, err
}

// ExecuteDelete preserves the native plan token and scope revalidation. Never
// fall back to an unplanned recursive delete when a native plan is rejected.
func (s Service) ExecuteDelete(ctx context.Context, plan vault.DeletePlan) error {
	planner, err := s.plannedDeleter(ctx, plan.Target)
	if err != nil {
		return err
	}
	plan.Target = slices.Clone(plan.Target)
	err = planner.ExecuteDelete(ctx, plan)
	// Even a failed execution may have deleted part of the planned hierarchy.
	s.Types.forget(vault.Node{Path: plan.Target, Kind: vault.FolderNode})
	return err
}
