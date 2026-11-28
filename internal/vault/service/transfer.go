package service

import (
	"context"
	"slices"

	"lazypass/internal/vault"
)

type TransferRequest struct {
	Source      vault.Node
	Destination vault.Path
	Name        string
	Move        bool
}

// SupportsTransfer never unlocks or queries a vault.
func (s Service) SupportsTransfer(kind vault.NodeKind) bool {
	switch kind {
	case vault.EntryNode:
		return s.Operations().EntryTransfer
	case vault.FolderNode:
		return s.Operations().FolderTransfer
	default:
		return false
	}
}

// NormalizeTransferSelection preserves order and removes descendants covered by
// a selected folder. Native containment must use already published metadata so
// this method remains safe to call while handling input.
func (s Service) NormalizeTransferSelection(nodes []vault.Node) []vault.Node {
	hierarchy, native := s.Provider.(vault.TransferHierarchy)
	var folders []int
	for i := range nodes {
		if nodes[i].Kind == vault.FolderNode {
			folders = append(folders, i)
		}
	}
	result := make([]vault.Node, 0, len(nodes))
	for i, node := range nodes {
		covered := false
		for _, j := range folders {
			if i == j {
				continue
			}
			parent := nodes[j]
			if native {
				covered = hierarchy.TransferContains(parent, node)
			} else {
				covered = len(node.Path) > len(parent.Path) && slices.Equal(node.Path[:len(parent.Path)], parent.Path)
			}
			if covered {
				break
			}
		}
		if !covered {
			node.Path = slices.Clone(node.Path)
			result = append(result, node)
		}
	}
	return result
}

func (s Service) validateTransfer(ctx context.Context, request TransferRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.provider(); err != nil {
		return err
	}
	if !s.SupportsTransfer(request.Source.Kind) {
		return vault.ErrUnsupported
	}
	if len(request.Source.Path) == 0 || request.Source.Path.Validate() != nil || request.Destination.Validate() != nil || (vault.Path{request.Name}).Validate() != nil {
		return vault.ErrInvalidPath
	}
	return nil
}

func (s Service) CheckTransfer(ctx context.Context, request TransferRequest) error {
	_, err := s.checkTransfer(ctx, request, false)
	return err
}

func (s Service) transferSource(ctx context.Context, request TransferRequest) (vault.Node, context.Context, error) {
	if err := s.validateTransfer(ctx, request); err != nil {
		return vault.Node{}, ctx, err
	}
	node, err := s.resolveNode(ctx, request.Source)
	if err == nil && node.ObjectID != "" {
		ctx = vault.WithExpectedScope(vault.WithExpectedObject(ctx, node.ObjectID), node.ObjectScope)
	}
	return node, ctx, err
}

func (s Service) checkTransfer(ctx context.Context, request TransferRequest, inspectOwnership bool) (bool, error) {
	node, ctx, err := s.transferSource(ctx, request)
	if err != nil {
		return false, err
	}
	if node.Kind == vault.FolderNode {
		return false, s.Provider.(vault.FolderTransfer).CheckFolderTransfer(ctx, node.Path, request.Destination, request.Name, request.Move)
	}
	if err := s.Provider.(vault.EntryTransfer).CheckTransfer(ctx, node.Path, request.Destination, request.Name, request.Move); err != nil {
		return false, err
	}
	if inspector, ok := s.Provider.(vault.OwnershipTransferInspector); inspectOwnership && ok {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		return inspector.ChangesOwnership(ctx, node.Path, request.Destination, request.Move)
	}
	return false, nil
}

// Transfer delegates to native operations, which revalidate the destination and
// preserve provider data and recovery guarantees. Preflight is not a reservation.
func (s Service) Transfer(ctx context.Context, request TransferRequest) error {
	node, ctx, err := s.transferSource(ctx, request)
	if err != nil {
		return err
	}
	if node.Kind == vault.FolderNode {
		err = s.Provider.(vault.FolderTransfer).TransferFolder(ctx, node.Path, request.Destination, request.Name, request.Move)
	} else {
		err = s.Provider.(vault.EntryTransfer).Transfer(ctx, node.Path, request.Destination, request.Name, request.Move)
	}
	// Native destinations may use generated IDs, and failed moves may be partial.
	s.Types.clear()
	return err
}

func (s Service) SupportsTransferRecovery() bool {
	return s.Operations().Recovery
}

// RecoverTransfers never permits interactive authentication. Native providers
// retain ownership of journals, bounded retries, and explicitly paused jobs.
func (s Service) RecoverTransfers(ctx context.Context) (vault.TransferRecoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return vault.TransferRecoveryResult{}, err
	}
	provider, ok := s.Provider.(vault.TransferRecoveryProvider)
	if !ok {
		return vault.TransferRecoveryResult{}, nil
	}
	result, err := provider.RecoverTransfers(vault.WithoutPrompt(ctx))
	if result.Completed+result.Failed+result.Pending != 0 {
		s.Types.clear()
	}
	return result, err
}
