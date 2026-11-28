package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lazypass/internal/config"
	"lazypass/internal/theme"
	"lazypass/internal/tui/shared"

	"github.com/gdamore/tcell/v2"
)

func TestPersistencePreservesInvalidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	invalid := []byte("length: [broken\n")
	if err := os.WriteFile(path, invalid, 0600); err != nil {
		t.Fatal(err)
	}
	a := NewApp(config.Defaults(), path, nil)
	if err := a.screen.saveOptions(a.CurrentOptions()); err == nil {
		t.Fatal("invalid config save accepted")
	}
	if err := a.screen.saveTheme("nord"); err == nil {
		t.Fatal("invalid config theme save accepted")
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != string(invalid) {
		t.Fatal("invalid config overwritten")
	}
}

func TestPreferenceWritesCoalesceAndReportFailures(t *testing.T) {
	var q preferenceWrites
	started, unblock := make(chan struct{}), make(chan struct{})
	var writes []int
	q.submit("theme", func() error { close(started); <-unblock; return nil })
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("writer did not start")
	}
	for i := range 10 {
		q.submit("generator options", func() error { writes = append(writes, i); return os.ErrPermission })
	}
	close(unblock)
	q.wg.Wait()
	if !slices.Equal(writes, []int{9}) || q.err(true) == nil || q.err(true) != nil || q.err(false) == nil {
		t.Fatal("coalescing or failure reporting failed")
	}
	q.submit("generator options", func() error { return nil })
	q.wg.Wait()
	if q.err(false) != nil {
		t.Fatal("successful retry retained write failure")
	}
}

func TestDeletingAppliedThemeRetainsLiveFallbackWhenConfigInvalid(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	palette, err := theme.Load("nord")
	if err != nil {
		t.Fatal(err)
	}
	if err := theme.Save("mine", palette); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	invalid := []byte("length: [broken\n")
	if err := os.WriteFile(path, invalid, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.Theme = "mine"
	a := NewApp(cfg, path, nil)
	for _, r := range "tdy" {
		themeKey(a, tcell.KeyRune, r)
	}
	if a.screen.cfg.Theme != theme.DefaultName() || a.screen.colors != shared.DefaultPalette() || !a.screen.themePanel.IsOpen() {
		t.Fatal("failed fallback save lost live fallback/error panel")
	}
	themeKey(a, tcell.KeyRune, 'q')
	if a.screen.colors != shared.DefaultPalette() {
		t.Fatal("close restored deleted theme")
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != string(invalid) {
		t.Fatal("invalid config overwritten")
	}
}
