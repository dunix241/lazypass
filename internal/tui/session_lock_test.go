package tui

import (
	"context"
	"testing"
	"time"

	"lazypass/internal/config"
	"lazypass/internal/vault/service"
)

type lockFixture struct {
	memoryVault
	locked chan struct{}
}

func (p *lockFixture) Lock() { close(p.locked) }

func TestSessionLockCancelsWorkAndLocksOffInputThread(t *testing.T) {
	p := &lockFixture{locked: make(chan struct{})}
	a := NewApp(config.Defaults(), "", nil, WithVaults([]NamedVault{{Service: service.Service{Provider: p}}}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.screen.operationContext = ctx
	a.screen.sessionContext, a.screen.sessionCancel = context.WithCancel(ctx)
	old := a.screen.sessionContext
	updates := make(chan func(), 1)
	a.screen.dispatch = func(_ context.Context, fn func()) { updates <- fn }
	a.screen.lockSessions()
	if old.Err() == nil || !a.screen.sessionLocking {
		t.Fatal("lock did not cancel session work")
	}
	select {
	case <-p.locked:
	case <-time.After(time.Second):
		t.Fatal("provider was not locked")
	}
	select {
	case fn := <-updates:
		fn()
	case <-time.After(time.Second):
		t.Fatal("lock completion missing")
	}
	if a.screen.sessionLocking || a.screen.sessionContext.Err() != nil {
		t.Fatal("session not ready for explicit unlock")
	}
}
