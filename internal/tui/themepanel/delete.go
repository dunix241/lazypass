package themepanel

import (
	"context"
	"slices"

	"lazypass/internal/debug"
	"lazypass/internal/theme"
	"lazypass/internal/tui/shared"
)

func (s *Panel) deleteTheme() {
	name := s.names[s.selected]
	s.run(func(context.Context) error { return theme.Delete(name) }, func(err error) {
		if err != nil {
			s.error, s.mode = err.Error(), themePicker
			return
		}
		s.names = slices.Delete(s.names, s.selected, s.selected+1)
		delete(s.palettes, name)
		s.error = ""
		s.mode, s.previewed = themePicker, false
		if s.currentTheme() == name {
			s.setPalette(shared.DefaultPalette())
			fallback := s.deps.UseDefaultTheme
			if fallback == nil {
				fallback = func() error { return s.saveTheme(theme.DefaultName()) }
			}
			if err := fallback(); err != nil {
				debug.Failure("theme fallback save", debug.IO)
				s.error = "Saving config: " + err.Error()
			}
			s.original, s.originalID = shared.DefaultPalette(), theme.DefaultName()
		} else {
			s.setPalette(s.original)
		}
		s.selected = max(0, slices.Index(s.names, s.originalID))
		if pending, ok := s.palettes[s.originalID]; ok {
			s.pending = pending
		} else {
			s.error = "Cannot load original theme"
		}
	})
}
