package themepanel

import (
	"context"
	"slices"

	"lazypass/internal/debug"
	"lazypass/internal/theme"
	"lazypass/internal/tui/shared"
)

type themePanelMode uint8

const (
	themePicker themePanelMode = iota
	themeName
	themeEditor
	themeDeleteConfirm
)

type Dependencies struct {
	Run             shared.OperationRunner
	CurrentPalette  func() shared.Palette
	CurrentTheme    func() string
	SetPalette      func(shared.Palette)
	SaveTheme       func(string) error
	UseDefaultTheme func() error
	Notify          func(shared.Level, string)
	Closed          func()
}

type Panel struct {
	generation   uint64
	busy         bool
	palettes     map[string]theme.Palette
	listViewport shared.ListViewport
	roleViewport shared.ListViewport
	open         bool
	mode         themePanelMode
	names        []string
	selected     int
	filtering    bool
	query        string
	original     shared.Palette
	originalID   string
	pending      theme.Palette
	name         string
	nameEdits    bool
	role         int
	colorText    string
	colorEdits   bool
	previewed    bool
	error        string
	deps         Dependencies
}

func New(deps Dependencies) *Panel { return &Panel{deps: deps} }
func (s *Panel) IsOpen() bool      { return s.open }
func (s *Panel) Close() {
	s.generation++
	s.open = false
	if s.deps.Closed != nil {
		s.deps.Closed()
	}
}
func (s *Panel) currentPalette() shared.Palette {
	if s.deps.CurrentPalette != nil {
		return s.deps.CurrentPalette()
	}
	return shared.DefaultPalette()
}
func (s *Panel) currentTheme() string {
	if s.deps.CurrentTheme != nil {
		return s.deps.CurrentTheme()
	}
	return theme.DefaultName()
}
func (s *Panel) setPalette(colors shared.Palette) {
	if s.deps.SetPalette != nil {
		s.deps.SetPalette(colors)
	}
}
func (s *Panel) saveTheme(name string) error {
	if s.deps.SaveTheme != nil {
		return s.deps.SaveTheme(name)
	}
	return nil
}

func (s *Panel) Open() bool {
	*s = Panel{open: true, generation: s.generation + 1, original: s.currentPalette(), originalID: s.currentTheme(), deps: s.deps}
	var names []string
	palettes := make(map[string]theme.Palette)
	s.run(func(ctx context.Context) error {
		var err error
		names, err = theme.List()
		if err != nil {
			return err
		}
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return err
			}
			if p, err := theme.Load(name); err == nil {
				palettes[name] = p
			}
		}
		return nil
	}, func(err error) {
		if err != nil {
			debug.Failure("theme list", debug.IO)
			if s.deps.Notify != nil {
				s.deps.Notify(shared.Error, "Unable to list themes")
			}
			s.Close()
			return
		}
		s.names, s.palettes = names, palettes
		s.selected = max(0, slices.Index(names, s.originalID))
		if len(names) > 0 {
			s.previewTheme(names[s.selected])
		}
	})
	return s.open
}

func (s *Panel) run(work func(context.Context) error, done func(error)) {
	generation := s.generation
	s.busy = true
	s.deps.Run.Execute(nil, work, func(err error) {
		if generation != s.generation || !s.open {
			return
		}
		s.busy = false
		done(err)
	})
}
