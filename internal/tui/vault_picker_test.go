package tui

import (
	"context"
	"errors"
	"github.com/gdamore/tcell/v2"
	"lazypass/internal/config"
	"lazypass/internal/state"
	"lazypass/internal/tui/notification"
	vaultui "lazypass/internal/tui/vault"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
	"path/filepath"
	"testing"
	"time"
)

type lifecycleTransferVault struct{ memoryVault }

func (*lifecycleTransferVault) CheckTransfer(context.Context, vault.Path, vault.Path, string, bool) error {
	return nil
}

func TestVaultSwitchClosesOutgoingStoreAndRecoveryNotice(t *testing.T) {
	a := NewApp(config.Defaults(), "", nil, WithVaults([]NamedVault{{Name: "a", Service: service.Service{Provider: &memoryVault{}}}, {Name: "b", Service: service.Service{Provider: &memoryVault{}}}}))
	old := a.screen.store
	old.OpenEdit(vault.Path{"fixture"})
	a.screen.recoveryStatus = "pending"
	a.screen.notifications.Show(notification.Message{ID: "transfer recovery", Text: "pending", Duration: -1}, time.Now())
	a.screen.activateVault(1)
	a.screen.overlay = storeOverlay
	old.Close()
	if old.IsOpen() || a.screen.overlay != storeOverlay || a.screen.recoveryStatus != "" || a.screen.notifications.Current() != nil {
		t.Fatal("outgoing store/recovery state leaked into new activation")
	}
}
func (*lifecycleTransferVault) Transfer(context.Context, vault.Path, vault.Path, string, bool) error {
	return nil
}

func TestVaultSwitchAndShutdownCancelPendingTransfer(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		p := &lifecycleTransferVault{memoryVault: memoryVault{nodes: map[string][]vault.Node{"": {{Name: "fixture", Path: vault.Path{"fixture"}, Kind: vault.EntryNode}}}}}
		a := NewApp(config.Defaults(), "", nil, WithVaults([]NamedVault{{Name: "first", Service: service.Service{Provider: p}}, {Name: "second", Service: service.Service{Provider: &memoryVault{}}}}), WithInitialRoute(VaultRoute))
		var work func(context.Context) error
		var done func(error)
		queued := vaultui.New(vaultui.Dependencies{Service: service.Service{Provider: p}, RunOperation: func(fn func(context.Context) error, finish func(error)) { work, done = fn, finish }})
		queued.Refresh()
		err := work(context.Background())
		done(err)
		a.screen.vault = queued
		a.screen.vaultViews[0] = queued
		queued.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'y', 0))
		queued.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'p', 0))
		if shutdown {
			a.screen.closeVaults()
		} else {
			a.screen.activateVault(1)
		}
		if err := work(context.Background()); !errors.Is(err, context.Canceled) {
			t.Fatalf("pending operation survived leaving vault: %v", err)
		}
		done(nil)
		if queued.IsTransferActive() {
			t.Fatal("canceled transfer remained busy")
		}
	}
}

func TestVaultSelectionPersistsAcrossSessions(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := config.Defaults()
	cfg.Vaults = config.Vaults{{Name: "first", Provider: "pass"}, {Name: "second", Provider: "age"}}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	items := []NamedVault{{Name: "first", Service: service.Service{Provider: &memoryVault{}}}, {Name: "second", Service: service.Service{Provider: &memoryVault{}}}}
	a := NewApp(cfg, path, nil, WithVaults(items), WithInitialRoute(VaultRoute))
	a.screen.openVaultPicker()
	a.screen.handleVaultPicker(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	a.screen.handleVaultPicker(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := state.LastVault(path)
	if err != nil {
		t.Fatal(err)
	}
	if selected != "second" || loaded.LastVault != "" || len(loaded.Vaults) != 2 {
		t.Fatal("selection not saved separately from config")
	}
	loaded.LastVault = selected
	b := NewApp(loaded, "", nil, WithVaults(items))
	if b.screen.vaultIndex != 1 {
		t.Fatal("last vault not restored")
	}
	loaded.LastVault = "removed"
	c := NewApp(loaded, "", nil, WithVaults(items))
	if c.screen.vaultIndex != 0 {
		t.Fatal("missing selection did not fall back")
	}
}

type lockingVault struct {
	memoryVault
	locked bool
}

func (p *lockingVault) Lock() { p.locked = true }

func TestShutdownLocksAllVaults(t *testing.T) {
	first, second := &lockingVault{}, &lockingVault{}
	a := NewApp(config.Defaults(), "", nil, WithVaults([]NamedVault{{Name: "first", Service: service.Service{Provider: first}}, {Name: "second", Service: service.Service{Provider: second}}}))
	a.screen.closeVaults()
	if !first.locked || !second.locked {
		t.Fatal("unselected vault identity not locked")
	}
}

func TestVaultPickerPreservesFolderStateAndRoutesWrites(t *testing.T) {
	aProvider := &memoryVault{nodes: map[string][]vault.Node{"": {{Name: "folder", Path: vault.Path{"folder"}, Kind: vault.FolderNode}}}}
	bProvider := &memoryVault{}
	a := NewApp(config.Defaults(), "", nil, WithVaults([]NamedVault{{Name: "first", Service: service.Service{Provider: aProvider}}, {Name: "second", Service: service.Service{Provider: bProvider}}}), WithInitialRoute(VaultRoute))
	if err := a.Init(); err != nil {
		t.Fatal(err)
	}
	a.screen.vault.Refresh()
	key := func(k tcell.Key, r rune) { a.screen.InputHandler()(tcell.NewEventKey(k, r, tcell.ModNone), nil) }
	key(tcell.KeyEnter, 0)
	key(tcell.KeyRune, 'V')
	if a.screen.overlay != vaultPickerOverlay {
		t.Fatal("V did not open picker")
	}
	key(tcell.KeyDown, 0)
	key(tcell.KeyEnter, 0)
	if a.screen.vaultIndex != 1 || len(a.screen.vault.CurrentPath()) != 0 {
		t.Fatal("vault not switched")
	}
	key(tcell.KeyRune, 'a')
	key(tcell.KeyEnter, 0)
	for _, r := range "entry" {
		key(tcell.KeyRune, r)
	}
	key(tcell.KeyEnter, 0)
	for _, r := range "fixture" {
		key(tcell.KeyRune, r)
	}
	key(tcell.KeyEnter, 0)
	if bProvider.store.Password != "fixture" || aProvider.store.Password != "" {
		t.Fatal("write routed to wrong vault")
	}
	key(tcell.KeyRune, 'V')
	key(tcell.KeyUp, 0)
	key(tcell.KeyEnter, 0)
	if a.screen.vault.CurrentPath().String() != "folder" {
		t.Fatal("folder state lost on switch")
	}
}

func TestVaultPickerShortcutFromGenerator(t *testing.T) {
	a := NewApp(config.Defaults(), "", nil, WithVaults([]NamedVault{{Name: "test", Service: service.Service{Provider: &memoryVault{}}}}))
	a.screen.InputHandler()(tcell.NewEventKey(tcell.KeyRune, 'V', tcell.ModShift), nil)
	if a.screen.overlay != vaultPickerOverlay || a.CurrentRoute() != GeneratorRoute {
		t.Fatal("V did not open picker while preserving generator route")
	}
}
