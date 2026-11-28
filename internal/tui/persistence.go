package tui

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"lazypass/internal/config"
	"lazypass/internal/generator"
	"lazypass/internal/state"
	"lazypass/internal/theme"
	"lazypass/internal/tui/shared"
)

// One writer preserves order per field, coalesces pending writes,
// and drains on exit after the event loop has stopped.
type preferenceWrites struct {
	mu         sync.Mutex
	pending    map[string]func() error
	running    bool
	wg         sync.WaitGroup
	failed     map[string]bool
	unreported bool
}

func (q *preferenceWrites) submit(field string, write func() error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		q.pending = make(map[string]func() error)
	}
	q.pending[field] = write
	if q.running {
		return
	}
	q.running = true
	q.wg.Go(func() {
		for {
			q.mu.Lock()
			if len(q.pending) == 0 {
				q.running = false
				q.mu.Unlock()
				return
			}
			batch := q.pending
			q.pending = nil
			q.mu.Unlock()
			for field, write := range batch {
				err := write()
				q.mu.Lock()
				if err == nil {
					delete(q.failed, field)
				} else {
					if q.failed == nil {
						q.failed = make(map[string]bool)
					}
					q.unreported = true
					q.failed[field] = true
				}
				q.mu.Unlock()
			}
		}
	})
}

func (q *preferenceWrites) err(onlyNew bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.failed) == 0 || onlyNew && !q.unreported {
		return nil
	}
	q.unreported = false
	return errors.New("Could not save " + strings.Join(slices.Sorted(maps.Keys(q.failed)), ", "))
}

func (s *screen) persist(field string, write func() error) error {
	if s.cfgPath == "" {
		return nil
	}
	if !s.running {
		return write()
	}
	s.preferences.submit(field, write)
	return nil
}

func (s *screen) toggleCompact() {
	compact := !s.cfg.Compact
	if err := s.saveConfig("compact mode", func(c *config.Config) { c.Compact = compact }); err != nil {
		s.notify(shared.Warning, "Could not save compact mode")
	}
}

func (s *screen) saveVaultSelection() error {
	name, path := s.vaults[s.vaultIndex].Name, s.cfgPath
	s.cfg.LastVault = name
	return s.persist("selected vault", func() error { return state.SaveVault(path, name) })
}

func (s *screen) saveOptions(options generator.Options) error {
	return s.saveConfig("generator options", func(c *config.Config) { *c = c.WithOptions(options) })
}

// The deleted theme must stop being the live selection even if persistence fails.
func (s *screen) useDefaultTheme() error {
	s.cfg.Theme = theme.DefaultName()
	return s.saveTheme(s.cfg.Theme)
}

func (s *screen) saveTheme(name string) error {
	return s.saveConfig("theme", func(c *config.Config) { c.Theme = name })
}

func (s *screen) saveConfig(field string, change func(*config.Config)) error {
	path := s.cfgPath
	err := s.persist(field, func() error { _, err := config.Update(path, change); return err })
	if err == nil {
		change(&s.cfg)
	}
	return err
}

func (s *screen) reportPreferenceErrors() {
	if err := s.preferences.err(true); err != nil {
		s.notify(shared.Warning, err.Error())
	}
}
