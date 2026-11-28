package service

import (
	"context"
	"errors"
	"testing"

	"lazypass/internal/vault"
)

type deletionPolicyProvider struct {
	mutationProvider
	behavior         vault.DeleteBehavior
	removed, deleted int
}

func (p *deletionPolicyProvider) DeleteBehavior(vault.Path) vault.DeleteBehavior { return p.behavior }
func (p *deletionPolicyProvider) RemoveFolder(context.Context, vault.Path) error {
	p.removed++
	return nil
}
func (p *deletionPolicyProvider) DeleteFolder(context.Context, vault.Path) error {
	p.deleted++
	return nil
}

func TestPreparedDeletionEnforcesNativePlanPolicy(t *testing.T) {
	node := vault.Node{Name: "scope", Path: vault.Path{"scope"}, Kind: vault.FolderNode}
	for _, required := range []bool{false, true} {
		p := &deletionPolicyProvider{mutationProvider: mutationProvider{deletable: true, err: vault.ErrUnsupported}, behavior: vault.DeleteBehavior{Collection: true, RequirePlan: required}}
		s := Service{Provider: p}
		prepared, err := s.PrepareDeletion(context.Background(), node, true)
		if required {
			if !errors.Is(err, vault.ErrUnsupported) || p.deleted != 0 {
				t.Fatal("required plan bypassed")
			}
			continue
		}
		if err != nil || prepared.Scope() != DeleteTreeScope {
			t.Fatal("optional unsupported plan did not permit native fallback")
		}
		if err := s.DeletePrepared(context.Background(), prepared); err != nil || p.deleted != 1 {
			t.Fatal("recursive preparation did not execute native folder deletion")
		}
	}
}

func TestPreparedDeletionBindsScopeAndPlan(t *testing.T) {
	p := &deletionPolicyProvider{mutationProvider: mutationProvider{deletable: true, plan: vault.DeletePlan{Target: vault.Path{"scope"}, Token: "native", Entries: 3, Containers: 2}}, behavior: vault.DeleteBehavior{Collection: true, RequirePlan: true}}
	s := Service{Provider: p}
	node := vault.Node{Name: "scope", Path: vault.Path{"scope"}, Kind: vault.FolderNode}
	prepared, err := s.PrepareDeletion(context.Background(), node, false)
	if err != nil || prepared.Scope() != RemoveCollectionScope {
		t.Fatal("collection removal semantics lost")
	}
	if err := s.DeletePrepared(context.Background(), prepared); err != nil || p.removed != 1 || p.calls != 0 {
		t.Fatal("collection removal used recursive plan")
	}
	prepared, err = s.PrepareDeletion(context.Background(), node, true)
	containers, entries := prepared.Counts()
	if err != nil || prepared.Scope() != DeletePlannedScope || containers != 2 || entries != 3 {
		t.Fatal("native plan summary lost")
	}
	node.Path[0] = "changed"
	p.err = vault.ErrConflict
	if err := s.DeletePrepared(context.Background(), prepared); !errors.Is(err, vault.ErrConflict) || p.deleted != 0 {
		t.Fatal("rejected prepared plan fell back")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.PrepareDeletion(ctx, node, true); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled preparation accepted")
	}
	if _, err := s.PrepareDeletion(context.Background(), vault.Node{Path: vault.Path{"scope"}, Protected: true}, true); !errors.Is(err, vault.ErrInvalidPath) {
		t.Fatal("protected target prepared")
	}
}
