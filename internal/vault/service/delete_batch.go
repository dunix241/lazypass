package service

import (
	"context"
	"errors"
	"slices"

	"lazypass/internal/vault"
)

type DeleteBatchResult struct {
	Completed int
	Uncertain bool
	Warning   error
}

// DeleteBatch is a captured, entry-only selection. Sequential prompt retries
// resume after confirmed deletions; an ambiguous failure cannot be replayed.
// Methods must not be called concurrently.
type DeleteBatch struct {
	service  Service
	nodes    []vault.Node
	result   DeleteBatchResult
	terminal error
}

func (s Service) NewDeleteBatch(nodes []vault.Node) (*DeleteBatch, error) {
	p, err := s.provider()
	if err != nil {
		return nil, err
	}
	if !p.Capabilities().Delete {
		return nil, vault.ErrUnsupported
	}
	if len(nodes) == 0 {
		return nil, vault.ErrInvalidPath
	}
	nodes = slices.Clone(nodes)
	seen := make(map[string]bool, len(nodes))
	for i, node := range nodes {
		path := node.Path.String()
		if node.Kind != vault.EntryNode || node.Protected || len(node.Path) == 0 || node.Path.Validate() != nil || seen[path] {
			return nil, vault.ErrInvalidPath
		}
		if node.ObjectID != "" {
			key := vault.NodeIdentity(node)
			if seen[key] {
				return nil, vault.ErrInvalidPath
			}
			seen[key] = true
		}
		seen[path] = true
		nodes[i].Path = slices.Clone(node.Path)
	}
	return &DeleteBatch{service: s, nodes: nodes}, nil
}

func (b *DeleteBatch) Execute(ctx context.Context, guards ...context.Context) (DeleteBatchResult, error) {
	if b.terminal != nil {
		return b.result, b.terminal
	}
	for b.result.Completed < len(b.nodes) {
		// Derived-context cancellation propagates asynchronously. Check original
		// request contexts too before starting another destructive operation.
		for _, guard := range guards {
			if err := guard.Err(); err != nil {
				b.terminal = err
				return b.result, err
			}
		}
		if err := ctx.Err(); err != nil {
			b.terminal = err
			return b.result, err
		}
		err := b.service.Delete(ctx, b.nodes[b.result.Completed])
		if vault.MutationCompleted(err) {
			if err != nil {
				b.result.Warning = err
			}
			b.result.Completed++
			continue
		}
		if errors.Is(err, vault.ErrPromptRequired) {
			return b.result, err
		}
		b.terminal = err
		b.result.Uncertain = true
		return b.result, err
	}
	return b.result, nil
}
