package bitwarden

import (
	"context"
	"errors"
	"io"
	"testing"

	"lazypass/internal/vault"
)

func TestNativeOperationsRejectExpectedIdentityInsideLock(t *testing.T) {
	p := New("", "", nil, nil)
	p.metadata = &snapshot{items: []item{{ID: "replacement", Name: "entry", Type: 1}}}
	ctx := vault.WithExpectedObject(context.Background(), "captured")
	if _, err := p.Read(ctx, vault.Path{"entry"}); !errors.Is(err, vault.ErrConflict) {
		t.Fatalf("read identity: %v", err)
	}
	if err := p.Delete(ctx, vault.Path{"entry"}); !errors.Is(err, vault.ErrConflict) {
		t.Fatalf("delete identity: %v", err)
	}
	p.metadata = &snapshot{items: []item{{ID: "replacement", Name: "entry", Type: 1}}}
	if err := p.Write(context.Background(), vault.Entry{ObjectID: "captured", Path: vault.Path{"entry"}}); !errors.Is(err, vault.ErrConflict) {
		t.Fatalf("editor identity: %v", err)
	}
}

type switchedAccountRunner struct{}

type revisionRunner struct{ gets int }

func (r *revisionRunner) Run(_ context.Context, args []string, _ io.Reader, _ []string) ([]byte, error) {
	if len(args) < 3 || args[0] != "get" || args[1] != "item" {
		return nil, errors.New("unexpected mutation")
	}
	r.gets++
	if r.gets == 1 {
		return []byte(`{"id":"fixture","name":"entry","type":1,"revisionDate":"old","login":{}}`), nil
	}
	return []byte(`{"id":"fixture","name":"entry","type":1,"revisionDate":"new","login":{}}`), nil
}

func TestEditedRevisionRejectsStaleSave(t *testing.T) {
	r := &revisionRunner{}
	p := New("", "", nil, r)
	p.session = "fixture-session"
	p.metadata = &snapshot{items: []item{{ID: "fixture", Name: "entry", Type: 1}}}
	e, err := p.Read(context.Background(), vault.Path{"entry"})
	if err != nil {
		t.Fatal(err)
	}
	e.Username = "edited"
	if err := p.Write(context.Background(), e); !errors.Is(err, vault.ErrConflict) || r.gets != 2 {
		t.Fatalf("stale write: %v, reads %d", err, r.gets)
	}
}

func (switchedAccountRunner) Run(context.Context, []string, io.Reader, []string) ([]byte, error) {
	return []byte(`{"status":"locked","userId":"account-b","serverUrl":"https://vault.bitwarden.com"}`), nil
}

func TestLiveCacheIdentityChangeDropsPreviousAccountState(t *testing.T) {
	p := New("", "", nil, switchedAccountRunner{})
	p.session = "public-fixture-session"
	p.metadata = &snapshot{objectScope: transferAccount(p.Server, "account-a")}
	p.browser.Store(p.metadata)
	if _, err := p.BrowserCacheIdentity(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.session != "" || p.metadata != nil || p.browser.Load() != nil {
		t.Fatal("previous account remained cached under new identity")
	}
}

func TestCapturedReadChecksCurrentAccountDespiteMatchingSnapshot(t *testing.T) {
	p := New("", "", nil, switchedAccountRunner{})
	scope := transferAccount(p.Server, "account-a")
	p.metadata = &snapshot{objectScope: scope, items: []item{{ID: "fixture", Name: "entry", Type: 1}}}
	p.browser.Store(p.metadata)
	_, err := p.Read(vault.WithExpectedScope(context.Background(), scope), vault.Path{"entry"})
	if !errors.Is(err, vault.ErrConflict) || p.metadata != nil || p.browser.Load() != nil {
		t.Fatal("stale account snapshot remained usable")
	}
}

func TestAccountBindingSurvivesMetadataInvalidation(t *testing.T) {
	p := New("", "", nil, switchedAccountRunner{})
	p.accountScope = transferAccount(p.Server, "account-a")
	p.session = "public-fixture-session"
	p.browser.Store(&snapshot{objectScope: p.accountScope})
	if _, err := p.BrowserCacheIdentity(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.session != "" || p.browser.Load() != nil || p.accountScope != transferAccount(p.Server, "account-b") {
		t.Fatal("metadata eviction lost account binding")
	}
}

func TestFreshSnapshotCannotReuseSessionAfterAccountSwitch(t *testing.T) {
	p := New("", "", nil, switchedAccountRunner{})
	p.accountScope, p.session = transferAccount(p.Server, "account-a"), "fixture-session"
	p.browser.Store(&snapshot{objectScope: p.accountScope})
	if _, err := p.snapshot(t.Context()); !errors.Is(err, vault.ErrConflict) || p.session != "" || p.browser.Load() != nil {
		t.Fatal("fresh listing reused previous login")
	}
}

func TestNativeReferencesRejectDifferentAccountScope(t *testing.T) {
	p := New("", "", nil, nil)
	p.metadata = &snapshot{objectScope: "account-b", items: []item{{ID: "same-id", Name: "entry", Type: 1}}}
	node := vault.Node{ObjectID: "same-id", ObjectScope: "account-a", Path: vault.Path{"entry"}, Kind: vault.EntryNode}
	if _, err := p.ResolveNode(context.Background(), node); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("cross-account reference accepted")
	}
	ctx := vault.WithExpectedScope(vault.WithExpectedObject(context.Background(), "same-id"), "account-a")
	if _, err := p.Read(ctx, node.Path); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("cross-account native read accepted")
	}
	if err := p.Write(context.Background(), vault.Entry{ObjectID: node.ObjectID, ObjectScope: node.ObjectScope, Path: node.Path}); !errors.Is(err, vault.ErrConflict) {
		t.Fatal("cross-account editor write accepted")
	}
}
