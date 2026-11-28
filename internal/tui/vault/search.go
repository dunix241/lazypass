package vault

import (
	"context"
	"maps"
	"slices"
	"time"

	"lazypass/internal/tui/shared"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
)

const searchTimeout = 30 * time.Second

// UI state is accessed only before dispatch or inside the dispatched callback.
func (s *View) loadSearchNodes() {
	s.CancelSearch()
	s.searchNodes = nil
	s.searchLoaded, s.searching = true, true
	parent := context.Background()
	if s.deps.Context != nil {
		if current := s.deps.Context(); current != nil {
			parent = current
		}
	}
	ctx, cancel := context.WithCancel(parent)
	s.searchCancel = cancel
	generation := s.searchGeneration
	root := slices.Clone(s.vaultPath)
	initial := cloneNodes(s.vaultNodes)
	provider := s.vault
	scope := s.cacheScope
	var results []vault.Node
	var parents map[string]vault.Path
	var partial bool
	s.deps.RunOperation.Execute(nil, func(worker context.Context) error {
		request, stop := operationContext(worker, ctx)
		defer stop()
		traversal, timeout := context.WithTimeout(request, searchTimeout)
		defer timeout()
		results, parents, partial = collectSearchNodes(vault.WithExpectedScope(traversal, scope), provider, root, initial)
		return request.Err()
	}, func(err error) {
		defer cancel()
		if generation != s.searchGeneration || !s.vaultFiltering {
			return
		}
		s.searchCancel = nil
		s.searching = false
		if err != nil || ctx.Err() != nil {
			return
		}
		s.searchNodes = results
		if s.locationParents == nil {
			s.locationParents = parents
		} else {
			maps.Copy(s.locationParents, parents)
		}
		s.rememberLocationLabels(results)
		s.vaultSelected = min(s.vaultSelected, max(0, len(s.filteredVaultNodes())-1))
		if partial {
			s.notify(shared.Warning, "Some folders could not be searched")
		}
	})
}

func (s *View) CancelSearch() {
	if s.searchCancel != nil {
		s.searchCancel()
		s.searchCancel = nil
	}
	s.searchGeneration++
	s.searching = false
}

func cloneNodes(nodes []vault.Node) []vault.Node {
	result := slices.Clone(nodes)
	for i := range result {
		result[i].Path = slices.Clone(result[i].Path)
	}
	return result
}

func collectSearchNodes(ctx context.Context, provider service.Service, root vault.Path, initial []vault.Node) ([]vault.Node, map[string]vault.Path, bool) {
	ctx = vault.WithoutPrompt(ctx)
	queue := []vault.Path{root}
	parents := make(map[string]vault.Path)
	rootKey := root.String()
	var results []vault.Node
	partial := false
	for head := 0; head < len(queue); head++ {
		if ctx.Err() != nil {
			return results, parents, true
		}
		path := queue[head]
		nodes := initial
		if head > 0 {
			var err error
			nodes, err = provider.List(ctx, path)
			if err != nil {
				partial = true
				continue
			}
		}
		for _, node := range nodes {
			if ctx.Err() != nil {
				return results, parents, true
			}
			// List defines visual containment. Native collection paths can use
			// sibling IDs even when one is displayed beneath the other.
			if len(node.Path) == 0 || node.Path.Validate() != nil {
				continue
			}
			if node.Kind != vault.EntryNode && node.Kind != vault.FolderNode {
				continue
			}
			node.Path = slices.Clone(node.Path)
			if node.Kind == vault.FolderNode {
				key := node.Path.String()
				if _, seen := parents[key]; seen || key == rootKey {
					continue
				}
				parents[key] = path
				queue = append(queue, node.Path)
			}
			results = append(results, node)
		}
	}
	return results, parents, partial
}
