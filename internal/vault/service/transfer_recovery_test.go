package service

import (
	"context"
	"errors"
	"testing"

	"lazypass/internal/vault"
)

type recoveryProvider struct {
	copyProvider
	calls int
	err   error
}

func (p *recoveryProvider) RecoverTransfers(ctx context.Context) (vault.TransferRecoveryResult, error) {
	p.calls++
	if !vault.IsNoninteractive(ctx) {
		return vault.TransferRecoveryResult{}, errors.New("recovery allowed prompts")
	}
	return vault.TransferRecoveryResult{Completed: 1, Pending: 2, Failed: 3}, p.err
}

func TestRecoveryUsesCachedOnlyContextAndPreservesPartialResults(t *testing.T) {
	p := &recoveryProvider{err: vault.ErrLocked}
	s := Service{Provider: p}
	if !s.SupportsTransferRecovery() {
		t.Fatal("native recovery not discovered")
	}
	ctx := vault.WithPassphrasePrompt(context.Background(), func(context.Context) (string, error) {
		t.Fatal("recovery requested passphrase")
		return "", nil
	})
	result, err := s.RecoverTransfers(ctx)
	if !errors.Is(err, vault.ErrLocked) || result != (vault.TransferRecoveryResult{Completed: 1, Pending: 2, Failed: 3}) {
		t.Fatalf("native recovery result changed: %#v %v", result, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.RecoverTransfers(ctx); !errors.Is(err, context.Canceled) || p.calls != 1 {
		t.Fatal("cancelled recovery reached provider")
	}
}

func TestRecoveryUnsupportedProvidersAreNoOp(t *testing.T) {
	for _, s := range []Service{{}, {Provider: copyProvider{}}} {
		if s.SupportsTransferRecovery() {
			t.Fatal("unsupported recovery advertised")
		}
		result, err := s.RecoverTransfers(context.Background())
		if err != nil || result != (vault.TransferRecoveryResult{}) {
			t.Fatalf("unsupported recovery: %#v %v", result, err)
		}
	}
}
