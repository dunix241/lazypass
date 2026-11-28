package service

import (
	"context"
	"slices"

	"lazypass/internal/vault"
)

// resolveNode keeps location-sensitive operations anchored to their captured
// native object. A native reference cannot silently degrade to a path lookup.
func (s Service) resolveNode(ctx context.Context, node vault.Node) (vault.Node, error) {
	if err := ctx.Err(); err != nil {
		return vault.Node{}, err
	}
	if node.ObjectID == "" {
		return node, nil
	}
	resolver, ok := s.Provider.(vault.NodeResolver)
	if !ok {
		return vault.Node{}, vault.ErrUnsupported
	}
	node.Path = slices.Clone(node.Path)
	resolved, err := resolver.ResolveNode(ctx, node)
	if err != nil {
		return vault.Node{}, err
	}
	if resolved.ObjectID != node.ObjectID || resolved.ObjectScope != node.ObjectScope || resolved.Kind != node.Kind {
		return vault.Node{}, vault.ErrConflict
	}
	return resolved, nil
}

func (s Service) ShowNode(ctx context.Context, node vault.Node) (vault.Entry, error) {
	resolved, err := s.resolveNode(ctx, node)
	if err != nil {
		return vault.Entry{}, err
	}
	ctx = vault.WithExpectedScope(ctx, node.ObjectScope)
	entry, err := s.Show(vault.WithExpectedObject(ctx, node.ObjectID), resolved.Path)
	if err == nil && node.ObjectID != "" && (entry.ObjectID != node.ObjectID || entry.ObjectScope != node.ObjectScope) {
		return vault.Entry{}, vault.ErrConflict
	}
	return entry, err
}
