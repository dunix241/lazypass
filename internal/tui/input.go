package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"lazypass/internal/tui/shared"
	"time"
)

func (s *screen) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return s.WrapInputHandler(func(event *tcell.EventKey, _ func(tview.Primitive)) {
		s.lastActivity = time.Now()
		if s.sessionLocking {
			return
		}
		if event.Key() == tcell.KeyCtrlL {
			s.lockSessions()
			return
		}
		if event.Key() >= tcell.KeyF2 && event.Key() <= tcell.KeyF12 && s.activateNotification(int(event.Key()-tcell.KeyF2)) {
			return
		}
		if s.unlock != nil {
			s.handleUnlock(event)
			return
		}
		if s.overlay == vaultPickerOverlay {
			s.handleVaultPicker(event)
			return
		}
		if s.overlay == keybindingsOverlay {
			s.handleKeybindings(event)
			return
		}
		if s.overlay == themeOverlay {
			s.themePanel.HandleKey(event)
			return
		}
		if s.overlay == storeOverlay {
			s.store.HandleKey(event)
			return
		}
		if s.route == VaultRoute && (s.vault.IsFiltering() || s.vault.IsConfirmingDelete() || s.vault.IsTransferActive()) {
			s.vault.HandleKey(event)
			return
		}
		if s.route == VaultRoute && event.Key() == tcell.KeyEscape && (s.vault.HasMarks() || s.vault.HasStagedTransfers()) {
			if s.vault.CancelMarkedDelete() {
				return
			}
			s.vault.ClearMarks()
			s.vault.ClearStagedTransfers()
			return
		}
		if event.Key() == tcell.KeyRune {
			switch event.Rune() {
			case 'z':
				s.toggleCompact()
				return
			case '?':
				s.openKeybindings()
				return
			}
		}
		if event.Key() == tcell.KeyEscape || (event.Key() == tcell.KeyRune && event.Rune() == 'q') {
			if err := s.saveVaultSelection(); err != nil {
				s.notify(shared.Warning, "Unable to save selected vault")
			}
			if err := s.saveOptions(s.generator.Options()); err != nil {
				s.notify(shared.Warning, "Could not save generator options")
			}
			s.quit()
			return
		}
		if event.Key() == tcell.KeyRune && event.Rune() == 'v' {
			s.switchRoute()
			return
		}
		if event.Key() == tcell.KeyRune && event.Rune() == 'V' {
			s.openVaultPicker()
			return
		}
		if s.route == VaultRoute {
			s.vault.HandleKey(event)
			return
		}
		s.generator.HandleKey(event, s.frame())
	})
}
