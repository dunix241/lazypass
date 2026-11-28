package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"lazypass/internal/vault"
)

type livePlacement struct{ kind, id, name, org, folder, members string }

func membershipKey(ids []string) string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return strings.Join(ids, ",")
}

func livePlacements(s snapshot) map[string]livePlacement {
	objects := make(map[string]livePlacement, len(s.items)+len(s.excluded)+len(s.collections))
	for _, entries := range [][]item{s.items, s.excluded} {
		for _, i := range entries {
			objects[i.ID] = livePlacement{"item", i.ID, i.Name, i.OrganizationID, i.FolderID, membershipKey(i.CollectionIDs)}
		}
	}
	for _, c := range s.collections {
		objects[c.ID] = livePlacement{"org-collection", c.ID, c.Name, c.OrganizationID, "", ""}
	}
	return objects
}

// Capture only placement from actual create replies, including replies the test
// subsequently hides from the provider. Names alone never authorize deletion.
type liveFixtureRunner struct {
	ExecRunner
	created map[string]livePlacement
}

func (r *liveFixtureRunner) start(t *testing.T, before snapshot, prefix string, suffixes ...string) {
	t.Helper()
	if before.objectScope == "" {
		t.Fatal("fixture account missing")
	}
	r.created = make(map[string]livePlacement, len(suffixes))
	for _, suffix := range suffixes {
		r.created[prefix+suffix] = livePlacement{}
	}
	for _, existing := range livePlacements(before) {
		if _, conflict := r.created[existing.name]; conflict {
			t.Fatal("fixture name already exists")
		}
	}
	t.Logf("disposable fixture prefix: %s", prefix)
}

func (r *liveFixtureRunner) Run(ctx context.Context, args []string, in io.Reader, env []string) ([]byte, error) {
	out, err := r.ExecRunner.Run(ctx, args, in, env)
	if err == nil && len(args) >= 2 && args[0] == "create" && (args[1] == "item" || args[1] == "org-collection") {
		var obj struct {
			ID, Name, OrganizationID, FolderID string
			CollectionIDs                      []string
		}
		if json.Unmarshal(out, &obj) != nil || obj.ID == "" {
			clear(out)
			return nil, errors.New("missing fixture create receipt")
		}
		if previous, expected := r.created[obj.Name]; !expected || previous.id != "" {
			clear(out)
			return nil, errors.New("unexpected fixture create receipt")
		}
		r.created[obj.Name] = livePlacement{args[1], obj.ID, obj.Name, obj.OrganizationID, obj.FolderID, membershipKey(obj.CollectionIDs)}
	}
	return out, err
}

func (r *liveFixtureRunner) active(before, now snapshot) ([]livePlacement, error) {
	if before.objectScope == "" || now.objectScope != before.objectScope {
		return nil, errors.New("fixture account changed")
	}
	baseline, current := livePlacements(before), livePlacements(now)
	var active []livePlacement
	for _, want := range r.created {
		if want.id == "" {
			continue
		}
		if _, existed := baseline[want.id]; existed {
			return nil, errors.New("fixture ID already existed")
		}
		if obj, exists := current[want.id]; exists {
			if obj != want {
				return nil, errors.New("fixture identity or placement changed")
			}
			active = append(active, obj)
			delete(current, obj.id)
		}
	}
	if !maps.Equal(current, baseline) {
		return nil, errors.New("unrelated item or collection placement changed, or fixture lacks a create receipt")
	}
	return active, nil
}

func (r *liveFixtureRunner) cleanup(t *testing.T, p *Provider, before snapshot) {
	t.Helper()
	ctx, cancel := context.WithTimeout(vault.WithExpectedScope(context.Background(), before.objectScope), 3*time.Minute)
	defer cancel()
	remaining := func() []livePlacement {
		s, err := p.deletionSnapshot(ctx)
		if err != nil {
			t.Fatal("fixture cleanup sync failed")
		}
		active, err := r.active(before, s)
		if err != nil {
			t.Fatal(err)
		}
		return active
	}
	for _, kind := range []string{"item", "org-collection"} {
		active := remaining()
		if len(active) == 0 {
			return
		}
		if kind == "org-collection" && slices.ContainsFunc(active, func(o livePlacement) bool { return o.kind == "item" }) {
			t.Fatal("fixture item still active before collection cleanup")
		}
		for _, obj := range active {
			if obj.kind != kind {
				continue
			}
			s, err := p.status(ctx)
			if err != nil || s.UserID == "" || transferAccount(p.Server, s.UserID) != before.objectScope {
				t.Fatal("fixture cleanup account mismatch")
			}
			args := []string{"delete", kind, obj.id}
			if kind == "org-collection" {
				args = append(args, "--organizationid", obj.org)
			}
			if _, err := p.run(ctx, args, nil); err != nil {
				t.Fatal("fixture cleanup failed; reconcile before retrying")
			}
		}
	}
	if len(remaining()) != 0 {
		t.Fatal("fixture cleanup incomplete")
	}
}

func TestLiveFixtureCleanupRejectsForeignMembership(t *testing.T) {
	before := snapshot{objectScope: "account", excluded: []item{{ID: "old", OrganizationID: "org"}}}
	current := before
	current.collections = []collection{{ID: "new", Name: "fixture", OrganizationID: "org"}}
	r := liveFixtureRunner{created: map[string]livePlacement{"fixture": {kind: "org-collection", id: "new", name: "fixture", org: "org"}}}
	if active, err := r.active(before, current); err != nil || len(active) != 1 {
		t.Fatal("expected only new collection to be eligible for cleanup")
	}
	current.excluded = slices.Clone(before.excluded)
	current.excluded[0].CollectionIDs = []string{"new"}
	if active, err := r.active(before, current); err == nil || len(active) != 0 {
		t.Fatal("foreign collection membership did not stop cleanup")
	}
}
