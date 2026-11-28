package vault

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeIdentitySurvivesBrowserRelocation(t *testing.T) {
	a := Node{ObjectID: "native-id", Path: Path{"one", "old"}, Kind: EntryNode}
	b := Node{ObjectID: "native-id", Path: Path{"two", "renamed"}, Kind: EntryNode}
	if NodeIdentity(a) != NodeIdentity(b) {
		t.Fatal("native identity depends on location")
	}
	b.ObjectID = "other-id"
	if NodeIdentity(a) == NodeIdentity(b) {
		t.Fatal("different objects collapsed")
	}
	data, err := json.Marshal(Entry{ObjectID: "runtime-only", Type: NoteEntry, Path: Path{"entry"}})
	if err != nil || strings.Contains(string(data), "runtime-only") {
		t.Fatal("runtime reference persisted in portable entry")
	}
}

func TestNativeIdentityIsAccountScoped(t *testing.T) {
	a := Node{ObjectID: "same", ObjectScope: "account-a", Kind: EntryNode}
	b := a
	b.ObjectScope = "account-b"
	if NodeIdentity(a) == NodeIdentity(b) {
		t.Fatal("different accounts share selection identity")
	}
}

func TestLegalEntryNamesDoNotCollideWithIdentityNamespaces(t *testing.T) {
	for _, tc := range []struct {
		name  string
		other Node
	}{
		{"folder:inbox", Node{Kind: FolderNode, Path: Path{"inbox"}}},
		{"item:id", Node{Kind: EntryNode, ObjectID: "id"}},
	} {
		local := Node{Kind: EntryNode, Path: Path{tc.name}}
		if local.Path.Validate() != nil || NodeIdentity(local) == NodeIdentity(tc.other) {
			t.Fatal("entry name collided with another selection")
		}
	}
}
