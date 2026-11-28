package bitwarden

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
)

type lostCreateResponseRunner struct {
	liveFixtureRunner
	hide    bool
	creates int
}

func (r *lostCreateResponseRunner) Run(ctx context.Context, args []string, in io.Reader, env []string) ([]byte, error) {
	out, err := r.liveFixtureRunner.Run(ctx, args, in, env)
	if len(args) > 1 && args[0] == "create" && args[1] == "item" {
		r.creates++
		if err == nil && r.hide {
			r.hide = false
			clear(out)
			return nil, errors.New("injected lost successful response")
		}
	}
	return out, err
}

func TestOwnershipAndRecoveryLive(t *testing.T) {
	dir := os.Getenv("LAZYPASS_BW_AUTH_DIR")
	if dir == "" {
		t.Skip("set live vault test settings")
	}
	prompt := func() (string, error) {
		data, err := os.ReadFile(os.Getenv("LAZYPASS_BW_AUTH_PASSWORD_FILE"))
		defer clear(data)
		return strings.TrimRight(string(data), "\r\n"), err
	}
	r := &lostCreateResponseRunner{}
	p := New(dir, os.Getenv("LAZYPASS_BW_AUTH_SERVER"), prompt, r)
	defer p.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	before, err := p.deletionSnapshot(ctx)
	if err != nil {
		t.Fatal("initial snapshot failed")
	}
	if len(before.organizations) == 0 {
		t.Fatal("organization required")
	}
	org := before.organizations[0].ID
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	prefix := "lazypass-ownership-" + hex.EncodeToString(nonce[:])
	r.start(t, before, prefix, "-source", "-copy", "-personal", "-org-clone")
	ctx = vault.WithExpectedScope(ctx, before.objectScope)
	defer r.cleanup(t, p, before)
	source, err := decode[collection](p.submit(ctx, []string{"create", "org-collection", "--organizationid", org}, collectionClonePayload(containerTransfer{organizationID: org, target: prefix + "-source"})))
	if err != nil || source.ID == "" {
		t.Fatal("source collection creation failed")
	}
	if _, err := p.deletionSnapshot(ctx); err != nil {
		t.Fatal("collection sync failed")
	}
	if err := p.TransferFolder(ctx, vault.Path{"Organizations", org, source.ID}, vault.Path{"Organizations", org}, prefix+"-copy", false); err != nil {
		t.Fatal("collection copy failed", err)
	}
	s, err := p.deletionSnapshot(ctx)
	if err != nil {
		t.Fatal("copy sync failed")
	}
	copyID := r.created[prefix+"-copy"].id
	c, err := s.organizationCollection(vault.Path{"Organizations", org, copyID})
	if err != nil || c.Name != prefix+"-copy" {
		t.Fatal("copied collection missing")
	}
	raw, err := decode[map[string]json.RawMessage](p.run(ctx, []string{"get", "org-collection", copyID, "--organizationid", org}, nil))
	if err != nil {
		t.Fatal("access read failed")
	}
	var users, groups []json.RawMessage
	if json.Unmarshal(raw["users"], &users) != nil || json.Unmarshal(raw["groups"], &groups) != nil || len(users)+len(groups) != 0 {
		t.Fatal("collection copy added sharing assignments")
	}
	t.Log("collection copy without sharing assignments passed")
	name := prefix + "-personal"
	if err := p.Create(ctx, vault.Entry{Path: vault.Path{"Folders", noFolderID, name}, Password: "public-fixture", Notes: "preserved"}); err != nil {
		t.Fatal("personal fixture creation failed")
	}
	s, err = p.deletionSnapshot(ctx)
	if err != nil {
		t.Fatal("fixture sync failed")
	}
	id := r.created[name].id
	path := vault.Path{"Folders", noFolderID, id}
	personal, err := s.resolve(path)
	if err != nil || personal.Name != name || personal.OrganizationID != "" || len(personal.CollectionIDs) != 0 {
		t.Fatal("personal fixture missing")
	}
	destination := vault.Path{"Organizations", org, copyID}
	r.hide = true
	creates := r.creates
	if err := p.Transfer(ctx, path, destination, prefix+"-org-clone", false); err != nil {
		t.Fatal("lost response recovery failed", err)
	}
	if r.creates != creates+1 {
		t.Fatal("creation repeated after lost response")
	}
	s, err = p.deletionSnapshot(ctx)
	if err != nil {
		t.Fatal("recovery sync failed")
	}
	count := 0
	for _, entry := range s.excluded {
		if entry.Name == prefix+"-org-clone" && entry.OrganizationID == org {
			if entry.ID != r.created[entry.Name].id || membershipKey(entry.CollectionIDs) != copyID {
				t.Fatal("recovered clone ID or collection differs from fixture")
			}
			count++
		}
	}
	if count != 1 {
		t.Fatal("recovered copy count differs from one")
	}
	t.Log("ownership-changing copy and lost-response reconciliation passed")
	svc := service.Service{Provider: p}
	batch := svc.NewTransferBatch([]service.TransferRequest{{Source: vault.Node{Path: path, Kind: vault.EntryNode, ObjectID: id, ObjectScope: s.objectScope}, Destination: destination, Name: name, Move: true}})
	check, err := batch.Check(ctx)
	if err != nil || !check.Requirements.ChangesOwnership {
		t.Fatalf("ownership preflight: %v", err)
	}
	result, err := batch.Execute(ctx, batch.Consent())
	if err != nil || len(result.Items) != 1 || result.Items[0].Status != service.TransferCompleted {
		t.Fatalf("ownership move receipt: %v", err)
	}
	s, err = p.deletionSnapshot(ctx)
	if err != nil {
		t.Fatal("ownership sync failed")
	}
	moved := r.created[name]
	moved.org, moved.members = org, copyID
	if livePlacements(s)[id] != moved {
		t.Fatal("ownership move did not preserve original ID in destination collection")
	}
	r.created[name] = moved
	t.Log("native ownership move preserved item ID")
}
