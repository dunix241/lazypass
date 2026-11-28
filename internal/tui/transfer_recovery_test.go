package tui

import (
	"context"
	"testing"
	"time"

	"lazypass/internal/tui/shared"
	vaultui "lazypass/internal/tui/vault"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
)

type recoveryVault struct {
	memoryVault
	calls       int
	err         error
	switchVault func()
}

func (p *recoveryVault) RecoverTransfers(ctx context.Context) (vault.TransferRecoveryResult, error) {
	p.calls++
	if !vault.IsNoninteractive(ctx) {
		panic("recovery allowed interactive authentication")
	}
	if p.switchVault != nil {
		p.switchVault()
	}
	return vault.TransferRecoveryResult{Pending: 1, Failed: 1}, p.err
}

func TestRecoveryTaskRetainsPendingNoticeAndDoesNotRetryPrompt(t *testing.T) {
	p := &recoveryVault{}
	s := &screen{
		vaults:   []NamedVault{{Service: service.Service{Provider: p}}},
		vault:    vaultui.New(vaultui.Dependencies{}),
		dispatch: func(_ context.Context, fn func()) { fn() },
	}
	job := s.transferRecoveryTask()
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	notice := s.notifications.Current()
	if p.calls != 1 || s.recoveryBusy || notice == nil || notice.Duration >= 0 || notice.Level != shared.Warning {
		t.Fatal("pending/failed recovery notice not retained")
	}
	s.notifications.Tick(time.Now().Add(time.Hour))
	if s.notifications.Current() == nil {
		t.Fatal("pending recovery expired")
	}
	p.err = vault.ErrPromptRequired
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.calls != 2 || s.recoveryBusy || s.notifications.Current().Duration >= 0 {
		t.Fatal("recovery prompted, retried, or lost persistent failure")
	}
}

func TestRecoveryTaskIgnoresStaleVaultResult(t *testing.T) {
	p := &recoveryVault{}
	s := &screen{
		vaults:   []NamedVault{{Service: service.Service{Provider: p}}},
		vault:    vaultui.New(vaultui.Dependencies{}),
		dispatch: func(_ context.Context, fn func()) { fn() },
	}
	p.switchVault = func() { s.vaultActivation++ }
	if err := s.transferRecoveryTask().Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.calls != 1 || s.recoveryBusy || s.notifications.Current() != nil || s.recoveryStatus != "" {
		t.Fatal("stale recovery updated active vault presentation")
	}
}
