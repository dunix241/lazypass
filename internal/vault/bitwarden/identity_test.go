package bitwarden

import (
	"testing"

	"lazypass/internal/vault"
)

func TestBrowserItemsExposeNativeIdentityDespiteDuplicateNames(t *testing.T) {
	s := snapshot{folders: []folder{{ID: "folder", Name: "destination"}}, items: []item{
		{ID: "one", Name: "same", FolderID: "folder", Type: 1},
		{ID: "two", Name: "same", FolderID: "folder", Type: 1},
	}}
	nodes, err := s.list(vault.Path{"Folders", "folder"})
	if err != nil || len(nodes) != 2 {
		t.Fatal("duplicate-name items lost")
	}
	if nodes[0].ObjectID != "one" || nodes[1].ObjectID != "two" || vault.NodeIdentity(nodes[0]) == vault.NodeIdentity(nodes[1]) {
		t.Fatal("duplicate names collapsed native identities")
	}
	s.items[0].Name = "renamed"
	next, err := s.list(vault.Path{"Folders", "folder"})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range next {
		if node.Name == "renamed" && vault.NodeIdentity(node) == vault.NodeIdentity(nodes[0]) {
			return
		}
	}
	t.Fatal("rename changed native selection identity")
}
