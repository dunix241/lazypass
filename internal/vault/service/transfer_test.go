package service

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"lazypass/internal/vault"
)

type transferCall struct {
	source, destination vault.Path
	name                string
	move, check         bool
}

type entryTransferProvider struct {
	copyProvider
	calls []transferCall
	err   error
}

func (p *entryTransferProvider) CheckTransfer(_ context.Context, source, destination vault.Path, name string, move bool) error {
	p.calls = append(p.calls, transferCall{source, destination, name, move, true})
	return p.err
}

func (p *entryTransferProvider) Transfer(_ context.Context, source, destination vault.Path, name string, move bool) error {
	p.calls = append(p.calls, transferCall{source, destination, name, move, false})
	return p.err
}

// Deliberately does not implement EntryTransfer.
type folderOnlyTransferProvider struct {
	copyProvider
	calls []transferCall
	err   error
}

func (p *folderOnlyTransferProvider) CheckFolderTransfer(_ context.Context, source, destination vault.Path, name string, move bool) error {
	p.calls = append(p.calls, transferCall{source, destination, name, move, true})
	return p.err
}

func (p *folderOnlyTransferProvider) TransferFolder(_ context.Context, source, destination vault.Path, name string, move bool) error {
	p.calls = append(p.calls, transferCall{source, destination, name, move, false})
	return p.err
}

func TestTransferRejectsBeforeProviderCall(t *testing.T) {
	valid := TransferRequest{Source: vault.Node{Path: vault.Path{"source"}, Kind: vault.EntryNode}, Name: "target"}
	for _, test := range []struct {
		name    string
		request TransferRequest
		cancel  bool
		want    error
	}{
		{"empty source", TransferRequest{Source: vault.Node{Kind: vault.EntryNode}, Name: "target"}, false, vault.ErrInvalidPath},
		{"source traversal", TransferRequest{Source: vault.Node{Path: vault.Path{".."}, Kind: vault.EntryNode}, Name: "target"}, false, vault.ErrInvalidPath},
		{"destination traversal", TransferRequest{Source: valid.Source, Destination: vault.Path{".."}, Name: "target"}, false, vault.ErrInvalidPath},
		{"empty name", TransferRequest{Source: valid.Source}, false, vault.ErrInvalidPath},
		{"nested name", TransferRequest{Source: valid.Source, Name: "nested/target"}, false, vault.ErrInvalidPath},
		{"unknown kind", TransferRequest{Source: vault.Node{Path: vault.Path{"source"}, Kind: 99}, Name: "target"}, false, vault.ErrUnsupported},
		{"unsupported folder", TransferRequest{Source: vault.Node{Path: vault.Path{"source"}, Kind: vault.FolderNode}, Name: "target"}, false, vault.ErrUnsupported},
		{"cancelled", valid, true, context.Canceled},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := &entryTransferProvider{}
			s := Service{Provider: p}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.cancel {
				cancel()
			}
			for _, run := range []func(context.Context, TransferRequest) error{s.CheckTransfer, s.Transfer} {
				if err := run(ctx, test.request); !errors.Is(err, test.want) {
					t.Fatalf("got %v, want %v", err, test.want)
				}
			}
			if len(p.calls) != 0 {
				t.Fatal("rejected request reached provider")
			}
		})
	}
	for _, s := range []Service{{}, {Provider: copyProvider{}}} {
		want := vault.ErrUnsupported
		if s.Provider == nil {
			want = vault.ErrUnavailable
		}
		if s.SupportsTransfer(vault.EntryNode) || s.SupportsTransfer(vault.FolderNode) || s.SupportsTransfer(99) {
			t.Fatal("unsupported provider advertises transfers")
		}
		for _, run := range []func(context.Context, TransferRequest) error{s.CheckTransfer, s.Transfer} {
			if err := run(context.Background(), valid); !errors.Is(err, want) {
				t.Fatalf("unsupported provider: %v", err)
			}
		}
	}
}

func TestTransferPreservesNativeChecksAndSavedWarnings(t *testing.T) {
	entry := &entryTransferProvider{}
	folder := &folderOnlyTransferProvider{}
	for _, test := range []struct {
		name     string
		provider vault.Provider
		kind     vault.NodeKind
		calls    *[]transferCall
		err      *error
	}{
		{"entry", entry, vault.EntryNode, &entry.calls, &entry.err},
		{"folder only", folder, vault.FolderNode, &folder.calls, &folder.err},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := Service{Provider: test.provider}
			if !s.SupportsTransfer(test.kind) || s.SupportsTransfer(test.kind^1) {
				t.Fatal("incorrect per-kind capability")
			}
			request := TransferRequest{Source: vault.Node{Path: vault.Path{"source"}, Kind: test.kind}, Name: "renamed", Move: true}
			if err := s.CheckTransfer(context.Background(), request); err != nil {
				t.Fatal(err)
			}
			if len(*test.calls) != 1 || !(*test.calls)[0].check {
				t.Fatal("preflight executed a mutation")
			}
			warning := vault.SavedWarning{}
			*test.err = warning
			var saved vault.SavedWarning
			if err := s.Transfer(context.Background(), request); !errors.As(err, &saved) {
				t.Fatalf("lost completed-write warning: %v", err)
			}
			want := []transferCall{{request.Source.Path, nil, "renamed", true, true}, {request.Source.Path, nil, "renamed", true, false}}
			if !reflect.DeepEqual(*test.calls, want) {
				t.Fatalf("native dispatch changed: %#v", *test.calls)
			}
			*test.err = vault.ErrConflict
			if err := s.Transfer(context.Background(), request); !errors.Is(err, vault.ErrConflict) {
				t.Fatalf("execution did not preserve native revalidation: %v", err)
			}
		})
	}
}

type nativeHierarchyProvider struct{ copyProvider }

func (nativeHierarchyProvider) TransferContains(parent, node vault.Node) bool {
	return parent.Path.String() == "Folders/parent-id" && node.Path.String() == "Folders/other-id/item"
}

func TestNormalizeTransferSelectionClonesPathsAndUsesNativeHierarchy(t *testing.T) {
	nodes := []vault.Node{
		{Path: vault.Path{"folder", "nested", "child"}, Kind: vault.EntryNode},
		{Path: vault.Path{"folder"}, Kind: vault.FolderNode},
		{Path: vault.Path{"folder-sibling"}, Kind: vault.EntryNode},
		{Path: vault.Path{"folder", "nested"}, Kind: vault.FolderNode},
	}
	want := []vault.Node{nodes[1], nodes[2]}
	got := (Service{}).NormalizeTransferSelection(nodes)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incorrect descendant selection: %#v", got)
	}
	got[0].Path[0] = "changed"
	got[0].Name = "changed"
	if nodes[1].Path[0] != "folder" || nodes[1].Name != "" {
		t.Fatal("normalized selection aliases input")
	}
	native := []vault.Node{
		{Path: vault.Path{"Folders", "other-id", "item"}, Kind: vault.EntryNode},
		{Path: vault.Path{"Folders", "parent-id"}, Kind: vault.FolderNode},
		{Path: vault.Path{"Folders", "parent-id", "not-a-native-child"}, Kind: vault.EntryNode},
	}
	got = (Service{Provider: nativeHierarchyProvider{}}).NormalizeTransferSelection(native)
	if !reflect.DeepEqual(got, native[1:]) {
		t.Fatalf("native hierarchy ignored or path fallback applied: %#v", got)
	}
}

func BenchmarkNormalize2000Entries(b *testing.B) {
	nodes := make([]vault.Node, 2000)
	for i := range nodes {
		nodes[i] = vault.Node{Kind: vault.EntryNode, Path: vault.Path{strconv.Itoa(i)}}
	}
	for b.Loop() {
		(Service{}).NormalizeTransferSelection(nodes)
	}
}
