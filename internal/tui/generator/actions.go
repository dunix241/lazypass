package generator

import (
	"context"
	"strconv"

	"lazypass/internal/app"
	"lazypass/internal/debug"
	"lazypass/internal/generator"
	"lazypass/internal/tui/shared"
)

func (s *View) Regenerate() error {
	if err := s.cfg.Validate(); err != nil {
		return err
	}
	s.generation++
	if !s.generating {
		s.startGeneration()
	}
	return nil
}

func (s *View) startGeneration() {
	opts, generation := s.cfg, s.generation
	s.generating = true
	s.password, s.bits, s.strength = "", 0, ""
	var result app.Result
	s.deps.Run.Execute(nil, func(ctx context.Context) error {
		return app.Generate(ctx, opts, 1, func(r app.Result) error { result = r; return nil })
	}, func(err error) {
		s.generating = false
		if generation != s.generation {
			s.startGeneration()
			return
		}
		if err != nil {
			s.notify(shared.Error, "Could not generate password")
			return
		}
		s.password, s.bits, s.strength = result.Password, result.EntropyBits, result.Strength
	})
}

func (s *View) move(delta int, frame shared.Frame) {
	for {
		s.selected = focus((int(s.selected) + delta + int(focusCount)) % int(focusCount))
		if !frame.Compact || s.selected != focusRegen {
			return
		}
	}
}
func (s *View) adjustLength(delta int) { s.setLength(s.cfg.Length + delta) }
func (s *View) typeLength(r rune) {
	if len(s.lengthText) >= 3 {
		s.lengthText = ""
	}
	s.lengthText += string(r)
	if n, err := strconv.Atoi(s.lengthText); err == nil && n >= generator.MinLength && n <= generator.MaxLength {
		s.setLength(n)
	}
}
func (s *View) setLength(n int) {
	n = max(generator.MinLength, min(generator.MaxLength, n))
	s.lengthText = strconv.Itoa(n)
	if n == s.cfg.Length {
		return
	}
	previous := s.cfg
	s.cfg.Length = n
	s.applyOptions(previous)
}

func (s *View) activate() {
	previous := s.cfg
	switch s.selected {
	case focusUpper:
		s.cfg.Upper = !s.cfg.Upper
	case focusLower:
		s.cfg.Lower = !s.cfg.Lower
	case focusNumbers:
		s.cfg.Numbers = !s.cfg.Numbers
	case focusSymbols:
		s.cfg.Symbols = !s.cfg.Symbols
	case focusAmbiguous:
		s.cfg.ExcludeAmbiguous = !s.cfg.ExcludeAmbiguous
	case focusStore:
		s.openStore()
		return
	case focusRegen:
		_ = s.Regenerate()
		return
	case focusCopy:
		s.copy()
		return
	case focusLength:
		return
	}
	if !s.cfg.Upper && !s.cfg.Lower && !s.cfg.Numbers && !s.cfg.Symbols {
		s.cfg = previous
		s.notify(shared.Warning, "Enable at least one character type")
		return
	}
	s.applyOptions(previous)
}

func (s *View) applyOptions(previous generator.Options) {
	if err := s.Regenerate(); err != nil {
		s.cfg, s.lengthText = previous, strconv.Itoa(previous.Length)
		s.notify(shared.Warning, "Cannot generate with these options")
		return
	}
	s.save()
}

func (s *View) copy() {
	if s.generating || s.copying {
		return
	}
	password := s.password
	s.copying = true
	s.deps.Run.Execute(nil, func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.deps.Copy == nil {
			return nil
		}
		return s.deps.Copy(password)
	}, func(err error) {
		s.copying = false
		if err != nil {
			debug.Failure("generator copy", debug.Clipboard)
			s.notify(shared.Error, "Clipboard unavailable")
			return
		}
		s.notify(shared.Success, "Copied to clipboard")
	})
}

func (s *View) openStore() {
	if !s.generating && s.deps.OpenStore != nil {
		s.deps.OpenStore()
	}
}
