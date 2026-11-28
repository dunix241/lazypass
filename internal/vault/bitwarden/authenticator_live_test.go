package bitwarden

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"lazypass/internal/otp"
	vaultui "lazypass/internal/tui/vault"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
)

// This opt-in test edits only newly created, uniquely identified public fixtures.
func TestAuthenticatorLive(t *testing.T) {
	dir := os.Getenv("LAZYPASS_BW_AUTH_DIR")
	if dir == "" {
		t.Skip("set authenticator test directory, server and password file")
	}
	r := &liveFixtureRunner{}
	p := New(dir, os.Getenv("LAZYPASS_BW_AUTH_SERVER"), func() (string, error) {
		data, err := os.ReadFile(os.Getenv("LAZYPASS_BW_AUTH_PASSWORD_FILE"))
		defer clear(data)
		return strings.TrimRight(string(data), "\r\n"), err
	}, r)
	defer p.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	before, err := p.deletionSnapshot(ctx)
	if err != nil {
		t.Fatal("initial synced snapshot failed")
	}
	var token [12]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	name := "lazypass-totp-" + hex.EncodeToString(token[:])
	r.start(t, before, name, "-personal", "-organization")
	ctx = vault.WithExpectedScope(ctx, before.objectScope)
	defer r.cleanup(t, p, before)
	for _, organization := range []bool{false, true} {
		label := "personal"
		path := vault.Path{"Folders", noFolderID, name + "-personal"}
		if organization {
			label = "organization"
			if len(before.collections) == 0 {
				t.Error("organization qualification needs an existing accessible collection")
				continue
			}
			group := before.collections[0]
			path = vault.Path{"Organizations", group.OrganizationID, group.ID, name + "-organization"}
		}
		if !t.Run(label, func(t *testing.T) {
			const first = "otpauth://totp/PublicFixture?secret=JBSWY3DPEHPK3PXP"
			const second = "otpauth://totp/PublicFixture?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&digits=8&algorithm=SHA256&period=60"
			importer := service.Service{Provider: p}
			results := importer.ImportEntries(ctx, []vault.Entry{{Path: path, Authenticator: first}}, nil)
			if len(results) != 1 || !results[0].Created() {
				t.Fatal("fixture batch creation failed")
			}
			s, err := p.deletionSnapshot(ctx)
			if err != nil {
				t.Fatal("fixture sync failed")
			}
			fixture := r.created[name+"-"+label]
			path[len(path)-1] = fixture.id
			entry, err := s.resolve(path)
			if err != nil || entry.Name != fixture.name || entry.FolderID != "" ||
				(organization && (entry.OrganizationID != path[1] || membershipKey(entry.CollectionIDs) != path[2])) ||
				(!organization && (entry.OrganizationID != "" || len(entry.CollectionIDs) != 0)) {
				t.Fatal("synced fixture ID or placement mismatch")
			}
			results = importer.ImportEntries(ctx, []vault.Entry{{Path: path, Authenticator: second}}, nil)
			if len(results) != 1 || results[0] != service.ImportConflict {
				t.Fatal("existing fixture was overwritten or incorrectly classified")
			}
			for _, expected := range []string{first, second, ""} {
				entry, err := p.Read(ctx, path)
				if err != nil || entry.Password != "" || entry.Username != "" || entry.AuthenticatorUnavailable {
					t.Fatal("authenticator-only fixture read failed")
				}
				if expected != first {
					entry.Authenticator = expected
					entry.AuthenticatorChanged = true
					if err := p.Write(ctx, entry); err != nil {
						t.Fatal("fixture authenticator edit failed")
					}
					entry, err = p.Read(ctx, path)
				}
				if err != nil || entry.Authenticator != expected {
					t.Fatal("authenticator round trip mismatch")
				}
				if expected != "" {
					key, err := otp.Parse(expected)
					if err != nil {
						t.Fatal("public fixture parse failed")
					}
					start := time.Now()
					code, err := p.AuthenticatorCode(ctx, path)
					end := time.Now()
					startCode, _, _ := key.Code(start)
					endCode, _, _ := key.Code(end)
					if err != nil || (code != startCode && code != endCode) {
						t.Fatal("native code did not match public fixture")
					}
					session, err := (service.Service{Provider: p}).LoadAuthenticator(vault.WithoutPrompt(ctx), path)
					if err != nil {
						t.Fatal("inline native session failed")
					}
					inline, remaining := session.Current(time.Now())
					if inline == "" || remaining <= 0 || session.Expiry.Unix()%int64(key.Period()/time.Second) != 0 {
						t.Fatal("inline native timing invalid")
					}
					entry.AuthenticatorChanged = false
					entry.Notes = "Public authenticator preservation fixture"
					if err := p.Write(ctx, entry); err != nil {
						t.Fatal("unrelated edit failed")
					}
				} else if _, err := p.AuthenticatorCode(ctx, path); err == nil {
					t.Fatal("removed authenticator still generated a code")
				}
			}
		}) {
			return
		}
	}
	t.Run("marked deletion through UI", func(t *testing.T) {
		snapshot, err := p.deletionSnapshot(ctx)
		if err != nil {
			t.Fatal("fixture listing failed")
		}
		fixtures, err := r.active(before, snapshot)
		if err != nil || len(fixtures) != 2 {
			t.Fatal("expected two active disposable fixtures")
		}
		var nodes []vault.Node
		for _, obj := range fixtures {
			nodes = append(nodes, vault.Node{Name: obj.name, Path: vault.Path{"Folders", noFolderID, obj.id}, Kind: vault.EntryNode, ObjectID: obj.id, ObjectScope: before.objectScope, Shared: obj.org != ""})
		}
		provider := &markedFixtureProvider{Provider: p, nodes: nodes}
		view := vaultui.New(vaultui.Dependencies{Service: service.Service{Provider: provider}, RunPrompted: func(work func(context.Context) error) error { return work(ctx) }})
		view.Refresh()
		for _, r := range "mjMd" {
			view.HandleKey(tcell.NewEventKey(tcell.KeyRune, r, 0))
		}
		if !view.IsConfirmingDelete() {
			t.Fatal("marked confirmation not opened")
		}
		view.PasteConfirmation("DELETE 2")
		view.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
		after, err := p.deletionSnapshot(ctx)
		if err != nil {
			t.Fatal("marked deletion verification failed")
		}
		if active, err := r.active(before, after); err != nil || len(active) != 0 {
			t.Fatal("marked fixture deletion or unrelated placement check failed")
		}
	})
}

// Restrict UI listing to captured fixture IDs so no existing entry can be marked.
type markedFixtureProvider struct {
	*Provider
	nodes []vault.Node
}

func (p *markedFixtureProvider) List(context.Context, vault.Path) ([]vault.Node, error) {
	return p.nodes, nil
}
