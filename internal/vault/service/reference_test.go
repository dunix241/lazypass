package service

import (
	"context"
	"errors"
	"testing"

	"lazypass/internal/vault"
)

type referenceProvider struct {
	entryTransferProvider
	current string
	reads   int
}

func (p *referenceProvider) ResolveNode(_ context.Context, node vault.Node) (vault.Node, error) {
	if node.ObjectID != p.current {
		return vault.Node{}, vault.ErrConflict
	}
	return node, nil
}
func (p *referenceProvider) Read(context.Context, vault.Path) (vault.Entry, error) {
	p.reads++
	return vault.Entry{ObjectID: p.current, Password: "public-fixture"}, nil
}

func TestNativeReferenceRejectsReplacedPathBeforeReadOrMutation(t *testing.T) {
	p := &referenceProvider{current: "replacement"}
	s := Service{Provider: p}
	node := vault.Node{Path: vault.Path{"same-name"}, Kind: vault.EntryNode, ObjectID: "captured"}
	if _, err := s.ShowNode(context.Background(), node); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("replacement read accepted")
	}
	request := TransferRequest{Source: node, Name: "copy"}
	if err := s.CheckTransfer(context.Background(), request); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("replacement preflight accepted")
	}
	if err := s.Transfer(context.Background(), request); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("replacement mutation accepted")
	}
	if err := s.Delete(context.Background(), node); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("replacement deletion accepted")
	}
	if p.reads != 0 || len(p.calls) != 0 {
		t.Fatal("rejected reference reached read/mutation")
	}
	p.current = "captured"
	if _, err := s.ShowNode(context.Background(), node); err != nil || p.reads != 1 {
		t.Fatal("valid reference rejected")
	}
}

func TestNativeReferenceDoesNotDegradeToPathOnlyProvider(t *testing.T) {
	s := Service{Provider: copyProvider{}}
	if _, err := s.ShowNode(context.Background(), vault.Node{Path: vault.Path{"entry"}, Kind: vault.EntryNode, ObjectID: "foreign"}); !errors.Is(err, vault.ErrUnsupported) {
		t.Fatal("foreign reference degraded to path")
	}
}
