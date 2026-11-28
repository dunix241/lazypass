package service

import (
	"context"
	"errors"
	"testing"

	"lazypass/internal/vault"
)

type mutationProvider struct {
	copyProvider
	deletable bool
	calls     int
	err       error
	plan      vault.DeletePlan
}

func (p *mutationProvider) Capabilities() vault.Capabilities {
	return vault.Capabilities{Delete: p.deletable}
}
func (p *mutationProvider) Rename(context.Context, vault.Node, string) error { p.calls++; return p.err }
func (p *mutationProvider) PlanDelete(_ context.Context, path vault.Path) (vault.DeletePlan, error) {
	p.calls++
	return p.plan, p.err
}
func (p *mutationProvider) ExecuteDelete(_ context.Context, plan vault.DeletePlan) error {
	p.calls++
	if plan.Token != p.plan.Token {
		return vault.ErrConflict
	}
	return p.err
}

func TestRenameGuardsMutationAndInvalidatesOldType(t *testing.T) {
	p := &mutationProvider{}
	s := Service{Provider: p, Types: &TypeCache{}}
	node := vault.Node{Path: vault.Path{"old"}, Kind: vault.EntryNode}
	s.Types.remember(vault.Entry{Path: node.Path, Type: vault.NoteEntry})
	for _, invalid := range []vault.Node{{}, {Path: vault.Path{".."}}, {Path: node.Path, Protected: true}, {Path: node.Path, Kind: 99}} {
		if err := s.Rename(context.Background(), invalid, "new"); !errors.Is(err, vault.ErrInvalidPath) {
			t.Fatalf("invalid rename: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Rename(ctx, node, "new"); !errors.Is(err, context.Canceled) || p.calls != 0 {
		t.Fatal("cancelled/invalid rename reached provider")
	}
	p.err = vault.SavedWarning{}
	var warning vault.SavedWarning
	if err := s.Rename(context.Background(), node, "new"); !errors.As(err, &warning) {
		t.Fatal("lost saved warning")
	}
	if s.Types.decorate([]vault.Node{node})[0].TypeKnown {
		t.Fatal("stale renamed type retained")
	}
}

func TestPlannedDeletePreservesTokenAndRejectsWithoutFallback(t *testing.T) {
	p := &mutationProvider{deletable: true, plan: vault.DeletePlan{Target: vault.Path{"scope"}, Token: "native-token", Entries: 2, Containers: 1}}
	s := Service{Provider: p, Types: &TypeCache{}}
	if !s.SupportsPlannedDelete() {
		t.Fatal("planned delete unavailable")
	}
	plan, err := s.PlanDelete(context.Background(), vault.Path{"scope"})
	if err != nil || plan.Token != p.plan.Token || plan.Entries != 2 {
		t.Fatal("native plan changed")
	}
	plan.Target[0] = "changed"
	if p.plan.Target[0] != "scope" {
		t.Fatal("returned plan aliases native state")
	}
	plan.Target[0] = "scope"
	s.Types.remember(vault.Entry{Path: vault.Path{"scope", "entry"}, Type: vault.NoteEntry})
	p.err = vault.ErrConflict
	if err := s.ExecuteDelete(context.Background(), plan); !errors.Is(err, vault.ErrConflict) || p.calls != 2 {
		t.Fatal("native rejection lost or retried")
	}
	if s.Types.decorate([]vault.Node{{Path: vault.Path{"scope", "entry"}}})[0].TypeKnown {
		t.Fatal("potentially partial delete retained type cache")
	}
	p.deletable = false
	if s.SupportsPlannedDelete() {
		t.Fatal("delete capability ignored")
	}
	if err := s.ExecuteDelete(context.Background(), plan); !errors.Is(err, vault.ErrUnsupported) || p.calls != 2 {
		t.Fatal("disabled delete reached provider")
	}
	p.deletable = true
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.ExecuteDelete(ctx, plan); !errors.Is(err, context.Canceled) || p.calls != 2 {
		t.Fatal("cancelled delete reached provider")
	}
}

func TestMutationUnsupportedProviders(t *testing.T) {
	for _, s := range []Service{{}, {Provider: copyProvider{}}} {
		want := vault.ErrUnsupported
		if s.Provider == nil {
			want = vault.ErrUnavailable
		}
		if s.SupportsRename() || s.SupportsPlannedDelete() {
			t.Fatal("unsupported capability advertised")
		}
		if err := s.Rename(context.Background(), vault.Node{Path: vault.Path{"entry"}}, "new"); !errors.Is(err, want) {
			t.Fatal(err)
		}
		if _, err := s.PlanDelete(context.Background(), vault.Path{"scope"}); !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
}
