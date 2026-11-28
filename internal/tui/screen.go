package tui

import (
	"context"
	"strings"
	"time"

	"lazypass/internal/config"
	"lazypass/internal/task"
	generatorui "lazypass/internal/tui/generator"
	"lazypass/internal/tui/notification"
	"lazypass/internal/tui/shared"
	"lazypass/internal/tui/themepanel"
	vaultui "lazypass/internal/tui/vault"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

type overlay uint8

const (
	noOverlay overlay = iota
	themeOverlay
	storeOverlay
	vaultPickerOverlay
	keybindingsOverlay
)

// screen is the single focused primitive and coordinates persistent child views.
type screen struct {
	statusSequence       uint64
	notificationMessages []*notification.Message
	statuses             notification.Manager
	recoveryBusy         bool
	recoveryStatus       string
	preferences          preferenceWrites
	keybindings          keybindingsState
	vaultPickerViewport  shared.ListViewport
	vaultActivation      uint64
	notificationTimer    *time.Timer
	notificationDeadline time.Time
	drawnNotification    *notification.Message
	loggedNotification   *notification.Message
	notifications        notification.Manager
	notificationBounds   []shared.Rect
	unlock               *unlockPrompt
	running              bool
	operationContext     context.Context
	sessionContext       context.Context
	sessionCancel        context.CancelFunc
	sessionLocking       bool
	lastActivity         time.Time
	tasks                *task.Scheduler
	*tview.Box
	cfg                 config.Config
	cfgPath             string
	generator           *generatorui.View
	vault               *vaultui.View
	store               *vaultui.StoreForm
	themePanel          *themepanel.Panel
	route               Route
	overlay             overlay
	vaultService        service.Service
	colors              shared.Palette
	quit                func()
	suspend             func(func()) bool
	vaults              []NamedVault
	vaultViews          []*vaultui.View
	vaultIndex          int
	vaultPickerSelected int
	dispatch            func(context.Context, func())
}

func (s *screen) Draw(screen tcell.Screen) {
	settings := s.cfg.Messages.Resolved()
	s.notifications.SetSlots(settings.Notifications.Slots)
	s.statuses.SetSlots(settings.Status.Slots)
	screen.HideCursor()
	s.notificationBounds = nil
	s.drawnNotification = nil
	x, y, width, height := s.GetRect()
	for yy := y; yy < y+height; yy++ {
		for xx := x; xx < x+width; xx++ {
			screen.SetContent(xx, yy, ' ', nil, tcell.StyleDefault.Background(s.colors.Base))
		}
	}
	l := s.contentLayout(width, height)
	if l.tooSmall {
		message := shared.Truncate("Resize terminal (min 32x18)", max(0, width-2))
		shared.PrintAt(screen, x+max(1, (width-uniseg.StringWidth(message))/2), y+height/2, message, s.colors.Warning)
		return
	}
	frame := s.frameFrom(l)
	logo := calculateLogoLayout(width, height)
	drawLogo(screen, logo, x, y, s.colors)
	s.drawHeaderStatus(screen, logo, x, y, width)
	footerRows := s.footerRows(width)
	if s.route == VaultRoute {
		s.vault.Draw(screen, frame)
	} else {
		s.generator.Draw(screen, frame)
	}
	for i, row := range footerRows {
		shared.PrintActionText(screen, shared.Rect{X: x + 1, Y: y + height - len(footerRows) + i, W: max(0, width-2), H: 1}, row, s.colors.Muted)
	}
	s.drawOperationStatuses(screen, x, y, width, height, len(footerRows))
	if s.overlay != noOverlay || s.unlock != nil {
		screen.HideCursor()
	}
	switch s.overlay {
	case themeOverlay:
		s.themePanel.Draw(screen, frame)
	case storeOverlay:
		s.store.Draw(screen, frame)
	case vaultPickerOverlay:
		s.drawVaultPicker(screen, frame)
	case keybindingsOverlay:
		s.drawKeybindings(screen, frame)
	}
	if s.unlock != nil {
		s.drawUnlock(screen, frame)
	}
}

func (s *screen) switchRoute() {
	s.vaultActivation++
	s.vault.ClearAuthenticators()
	s.vault.CancelSearch()
	s.generator.ReleaseMouse()
	if s.route == GeneratorRoute {
		s.route = VaultRoute
		s.refreshVaultEarly()
		return
	}
	s.route = GeneratorRoute
}

func (s *screen) frame() shared.Frame {
	_, _, w, h := s.GetRect()
	return s.frameFrom(s.contentLayout(w, h))
}

func (s *screen) contentLayout(w, h int) layout {
	l := calculateLayout(w, h)
	settings := s.cfg.Messages.Resolved()
	notificationRows := s.notificationRows(w, h)
	statusRows := len(s.statuses.Visible())
	top, bottom := 0, 0
	if strings.HasPrefix(settings.Notifications.Position, "top") {
		top = notificationRows
	} else {
		bottom = notificationRows
	}
	if strings.HasPrefix(settings.Status.Position, "top") && statusRows > 0 {
		logo := calculateLogoLayout(w, h)
		top += logo.y + logo.h + statusRows
	} else {
		bottom += statusRows
	}
	l.card.Y = max(l.card.Y, top)
	if s.vault != nil && s.generator != nil {
		l.card.H = min(l.card.H, max(1, h-l.card.Y-len(s.footerRows(w))-bottom))
	}
	return l
}

func (s *screen) frameFrom(l layout) shared.Frame {
	x, y, w, h := s.GetRect()
	return shared.Frame{
		Viewport: shared.Rect{X: x, Y: y, W: w, H: h},
		Card:     l.card.Translate(x, y),
		Compact:  l.compact,
		Short:    l.short,
		Palette:  s.colors,
		NerdFont: s.cfg.NerdFont,
	}
}

func (s *screen) openStoreForm() {
	s.openOverlay(storeOverlay, s.store.Open)
}

func (s *screen) openThemePanel() {
	s.openOverlay(themeOverlay, s.themePanel.Open)
}

func (s *screen) openVaultAdd() {
	s.openOverlay(storeOverlay, func() bool { return s.store.OpenAdd(s.vault.CurrentPath()) })
}

func (s *screen) openVaultEdit(path vault.Path) {
	s.openOverlay(storeOverlay, func() bool { return s.store.OpenEdit(path) })
}

func (s *screen) openOverlay(kind overlay, open func() bool) {
	if s.overlay != noOverlay {
		return
	}
	s.generator.ReleaseMouse()
	if open() {
		s.overlay = kind
	}
}
