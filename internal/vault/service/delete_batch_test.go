package service

import (
	"context"
	"errors"
	"testing"

	"lazypass/internal/vault"
)

type batchDeleteProvider struct {
	copyProvider
	calls []string
	run   func(string) error
}

func (*batchDeleteProvider) Capabilities() vault.Capabilities {
	return vault.Capabilities{Delete: true}
}
func (p *batchDeleteProvider) Delete(_ context.Context, path vault.Path) error {
	p.calls = append(p.calls, path.String())
	return p.run(path.String())
}

func deleteNodes() []vault.Node {
	return []vault.Node{{Path: vault.Path{"one"}, Kind: vault.EntryNode}, {Path: vault.Path{"two"}, Kind: vault.EntryNode}}
}

func TestDeleteBatchPromptRetryRetainsCompletedAndCapturedPaths(t *testing.T) {
	prompt := true
	p := &batchDeleteProvider{run: func(path string) error {
		if path == "two" && prompt {
			return vault.ErrPromptRequired
		}
		return nil
	}}
	nodes := deleteNodes()
	b, err := (Service{Provider: p}).NewDeleteBatch(nodes)
	if err != nil {
		t.Fatal(err)
	}
	nodes[0].Path[0] = "replacement"
	result, err := b.Execute(context.Background())
	if !errors.Is(err, vault.ErrPromptRequired) || result.Completed != 1 || result.Uncertain {
		t.Fatal("prompt lost confirmed deletion")
	}
	prompt = false
	result, err = b.Execute(context.Background())
	if err != nil || result.Completed != 2 || len(p.calls) != 3 || p.calls[0] != "one" || p.calls[2] != "two" {
		t.Fatal("retry replayed or redirected deletion")
	}
	if _, err := b.Execute(context.Background()); err != nil || len(p.calls) != 3 {
		t.Fatal("completed batch replayed")
	}
}

func TestDeleteBatchCancellationAndUncertaintyCannotReplay(t *testing.T) {
	for _, during := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		p := &batchDeleteProvider{run: func(string) error {
			cancel()
			if during {
				return context.Canceled
			}
			return nil
		}}
		b, err := (Service{Provider: p}).NewDeleteBatch(deleteNodes())
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			result, err := b.Execute(ctx)
			want := 1
			if during {
				want = 0
			}
			if !errors.Is(err, context.Canceled) || result.Completed != want || result.Uncertain != during {
				t.Fatal("cancellation receipts incorrect")
			}
		}
		if len(p.calls) != 1 {
			t.Fatal("cancelled or uncertain batch replayed")
		}
		cancel()
	}
}

func TestDeleteBatchRejectsEntireInvalidSelectionBeforeMutation(t *testing.T) {
	p := &batchDeleteProvider{run: func(string) error { return nil }}
	for _, nodes := range [][]vault.Node{nil, {{Path: vault.Path{"folder"}, Kind: vault.FolderNode}}, {{Path: vault.Path{"entry"}, Kind: vault.EntryNode, Protected: true}}, {{Path: vault.Path{".."}, Kind: vault.EntryNode}}, {deleteNodes()[0], deleteNodes()[0]}} {
		if _, err := (Service{Provider: p}).NewDeleteBatch(nodes); !errors.Is(err, vault.ErrInvalidPath) {
			t.Fatal("invalid selection accepted")
		}
	}
	if len(p.calls) != 0 {
		t.Fatal("validation mutated provider")
	}
}

func TestDeleteBatchChecksOriginalCancellationBeforeNextItem(t *testing.T) {
	request, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &batchDeleteProvider{run: func(string) error { cancel(); return nil }}
	b, err := (Service{Provider: p}).NewDeleteBatch(deleteNodes())
	if err != nil {
		t.Fatal(err)
	}
	result, err := b.Execute(context.Background(), request)
	if !errors.Is(err, context.Canceled) || result.Completed != 1 || len(p.calls) != 1 {
		t.Fatal("original cancellation did not stop next mutation")
	}
}

func TestDeleteBatchRejectsAliasesOfSameItem(t *testing.T) {
	nodes := deleteNodes()
	for i := range nodes {
		nodes[i].ObjectScope, nodes[i].ObjectID = "account", "same-item"
	}
	if _, err := (Service{Provider: &batchDeleteProvider{}}).NewDeleteBatch(nodes); !errors.Is(err, vault.ErrInvalidPath) {
		t.Fatal("same item would be deleted twice")
	}
}

func TestDeleteBatchCountsCompletedDeletionWithMetadataWarning(t *testing.T) {
	p := &batchDeleteProvider{run: func(string) error { return vault.SavedWarning{Message: "Deleted; metadata warning"} }}
	b, err := (Service{Provider: p}).NewDeleteBatch(deleteNodes())
	if err != nil {
		t.Fatal(err)
	}
	result, err := b.Execute(context.Background())
	if err != nil || result.Completed != 2 || result.Warning == nil || result.Uncertain {
		t.Fatal("completed deletion warning lost or treated as retryable failure")
	}
}
