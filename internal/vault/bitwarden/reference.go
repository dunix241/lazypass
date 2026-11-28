package bitwarden

import (
	"context"

	"lazypass/internal/vault"
)

func (p *Provider) ResolveNode(ctx context.Context, node vault.Node) (vault.Node, error) {
	if err := validPath(node.Path); err != nil {
		return vault.Node{}, err
	}
	if node.ObjectID == "" {
		return vault.Node{}, vault.ErrInvalidPath
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := p.snapshot(ctx)
	if err != nil {
		return vault.Node{}, err
	}
	if node.Kind == vault.FolderNode {
		if s.objectScope != node.ObjectScope {
			return vault.Node{}, vault.ErrConflict
		}
		var id string
		switch {
		case len(node.Path) == 2 && node.Path[0] == "Folders":
			id, err = s.folderID(node.Path[1])
		case len(node.Path) == 3 && node.Path[0] == "Organizations":
			var c collection
			c, err = s.organizationCollection(node.Path)
			id = c.ID
		default:
			return vault.Node{}, vault.ErrInvalidPath
		}
		if err != nil {
			return vault.Node{}, err
		}
		if id != node.ObjectID {
			return vault.Node{}, vault.ErrConflict
		}
		return node, nil
	}
	if node.Kind != vault.EntryNode {
		return vault.Node{}, vault.ErrInvalidPath
	}
	entry, err := s.resolve(node.Path)
	if err != nil {
		return vault.Node{}, err
	}
	if entry.ID != node.ObjectID {
		return vault.Node{}, vault.ErrConflict
	}
	if node.ObjectScope != s.objectScope {
		return vault.Node{}, vault.ErrConflict
	}
	return node, nil
}
