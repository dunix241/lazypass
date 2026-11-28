package browsercache

import (
	"os"
	"path/filepath"
	"testing"

	"lazypass/internal/vault"
)

func TestCacheAcrossStoreInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "browser.json")
	s := &Store{Path: path}
	nodes := []vault.Node{{Name: "entry", Path: vault.Path{"Personal", "entry"}, Kind: vault.EntryNode}}
	if err := s.Save(vault.Path{"Personal"}, nodes); err != nil {
		t.Fatal(err)
	}
	loaded, err := (&Store{Path: path}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded["Personal"]) != 1 {
		t.Fatal("cache did not survive new instance")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("cache permissions")
	}
}

func TestCorruptCacheRecoversOnSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "browser.json")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Store{Path: path}
	if _, err := s.Load(); err == nil {
		t.Fatal("corruption accepted")
	}
	if err := s.Save(nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err != nil {
		t.Fatal(err)
	}
}

func TestAuthenticatorHintFollowsCapturedItem(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "cache.json")}
	original := vault.Node{Kind: vault.EntryNode, Path: vault.Path{"old"}, ObjectID: "first", ObjectScope: "account"}
	alias, replacement, otherAccount := original, original, original
	alias.Path = vault.Path{"alias"}
	replacement.ObjectID = "second"
	otherAccount.ObjectScope = "other"
	if err := s.Save(nil, []vault.Node{alias, replacement, otherAccount}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAuthenticator(original, true); err != nil {
		t.Fatal(err)
	}
	locations, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	nodes := locations[vault.Path(nil).String()]
	if len(nodes) != 3 || !nodes[0].HasAuthenticator || nodes[1].HasAuthenticator || nodes[2].HasAuthenticator {
		t.Fatalf("incorrect presence hints: %+v", nodes)
	}
}

func TestCacheScopeSeparatesAccounts(t *testing.T) {
	base := &Store{Path: filepath.Join(t.TempDir(), "base.json")}
	a, b := base.Scoped("server/account-a"), base.Scoped("server/account-b")
	if a.Path == b.Path || a.Path != base.Scoped("server/account-a").Path {
		t.Fatal("unstable account isolation")
	}
	if err := a.Save(nil, []vault.Node{{Name: "a", Path: vault.Path{"a"}, Kind: vault.EntryNode}}); err != nil {
		t.Fatal(err)
	}
	locations, err := b.Load()
	if err != nil || len(locations) != 0 {
		t.Fatal("account b read account a cache")
	}
}
