package service_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	agecrypto "filippo.io/age"
	"lazypass/internal/vault"
	ageprovider "lazypass/internal/vault/age"
	"lazypass/internal/vault/service"
)

func TestServiceTransfersPreserveAgeCiphertextAndTree(t *testing.T) {
	root := t.TempDir()
	identity, err := agecrypto.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	if err := ageprovider.InitializeRecipient(root, identity.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	p := ageprovider.New(root, "", func() (string, error) {
		t.Fatal("ciphertext transfer requested unlock")
		return "", nil
	})
	ctx := context.Background()
	if err := p.Create(ctx, vault.Entry{Path: vault.Path{"source", "entry"}, Type: vault.NoteEntry, Notes: "public fixture"}); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(root, "source", "entry.age"))
	if err != nil {
		t.Fatal(err)
	}
	s := service.Service{Provider: p}
	for _, request := range []service.TransferRequest{
		{Source: vault.Node{Path: vault.Path{"source", "entry"}, Kind: vault.EntryNode}, Name: "copy"},
		{Source: vault.Node{Path: vault.Path{"source"}, Kind: vault.FolderNode}, Name: "moved", Move: true},
	} {
		batch := s.NewTransferBatch([]service.TransferRequest{request})
		if _, err := batch.Check(ctx); err != nil {
			t.Fatal(err)
		}
		result, err := batch.Execute(ctx, service.TransferConsent{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Items) != 1 || result.Items[0].Status != service.TransferCompleted {
			t.Fatal("native operation missing completion receipt")
		}
	}
	for _, path := range []string{"copy.age", filepath.Join("moved", "entry.age")} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || !bytes.Equal(got, original) {
			t.Fatal("service transfer changed native ciphertext or lost tree data")
		}
	}
	if _, err := os.Stat(filepath.Join(root, "source")); !os.IsNotExist(err) {
		t.Fatal("move retained source folder")
	}
	nodes, err := s.List(ctx, vault.Path{"moved"})
	if err != nil || len(nodes) != 1 || !nodes[0].TypeKnown || nodes[0].EntryType != vault.NoteEntry {
		t.Fatal("service transfer lost native type metadata")
	}
}
