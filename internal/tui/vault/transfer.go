package vault

import (
	"context"
	"errors"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"lazypass/internal/tui/input"
	"lazypass/internal/tui/shared"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
	"slices"
)

type transferState struct {
	stagedIDs       map[string]bool
	ownershipDialog *shared.Confirmation
	batch           *service.TransferBatch
	consent         service.TransferConsent
	nodes           []vault.Node
	move            bool
	busy            bool
	conflict        bool
	rename          bool
	editor          input.Editor
	index           int
	names           []string
	cancel          context.CancelFunc
	blocked         bool
}

func (s *View) HasStagedTransfers() bool { return len(s.transfer.nodes) > 0 }

func (s *View) ClearStagedTransfers() { s.transfer.setNodes(nil) }

func (t *transferState) setNodes(nodes []vault.Node) {
	t.nodes, t.stagedIDs = nodes, nil
	if len(nodes) != 0 {
		t.stagedIDs = make(map[string]bool, len(nodes))
		for _, node := range nodes {
			t.stagedIDs[markID(node)] = true
		}
	}
}

func (s *View) CancelTransfer() {
	s.transfer.ownershipDialog = nil
	s.renameTarget = nil
	if s.transfer.cancel != nil {
		s.transfer.cancel()
	}
	s.transfer.conflict = false
}

func (s *View) PasteTransferName(text string) {
	if (s.transfer.conflict && s.transfer.rename) || s.renameTarget != nil {
		_ = s.transfer.editor.Insert(text, input.Options{MaxBytes: 255})
	}
}

func (s *View) stageTransfer(move bool) {
	if s.deleting || s.transfer.busy {
		return
	}
	var nodes []vault.Node
	seen := map[string]bool{}
	if len(s.marks) != 0 {
		for _, node := range s.vaultDisplayNodes() {
			id := markID(node)
			if s.marks[id] && !seen[id] && s.markable(node) {
				nodes = append(nodes, node)
				seen[id] = true
			}
		}
	}
	if len(nodes) == 0 {
		if node, ok := s.selectedVaultNode(); ok && s.markable(node) {
			nodes = append(nodes, node)
			seen[markID(node)] = true
		}
	}
	if len(nodes) == 0 {
		return
	}
	if s.transfer.move == move && !s.transfer.blocked && len(s.transfer.nodes) != 0 {
		remaining := make([]vault.Node, 0, len(s.transfer.nodes)+len(nodes))
		for _, staged := range s.transfer.nodes {
			id := markID(staged)
			if seen[id] {
				delete(seen, id)
			} else {
				remaining = append(remaining, staged)
			}
		}
		for _, node := range nodes {
			if seen[markID(node)] {
				remaining = append(remaining, node)
			}
		}
		nodes = remaining
	}
	nodes = s.vault.NormalizeTransferSelection(nodes)
	for _, node := range nodes {
		if !s.vault.SupportsTransfer(node.Kind) {
			s.notify(shared.Warning, "Selected item transfers unavailable")
			return
		}
	}
	s.transfer = transferState{move: move}
	s.transfer.setNodes(nodes)
}

func (s *View) pasteEntries() {
	t := &s.transfer
	if len(t.nodes) == 0 || t.busy || s.deleting {
		return
	}
	if t.blocked {
		s.notify(shared.Warning, "Previous paste has an uncertain result; refresh and stage entries again before retrying")
		return
	}
	if s.vaultFiltering {
		s.notify(shared.Warning, "Leave search before pasting into a folder")
		return
	}
	destination := slices.Clone(s.vaultPath)
	t.names = make([]string, len(t.nodes))
	t.index = 0
	t.consent = service.TransferConsent{}
	requests := make([]service.TransferRequest, len(t.nodes))
	for i, node := range t.nodes {
		t.names[i] = node.Name
		requests[i] = service.TransferRequest{Source: node, Destination: destination, Name: node.Name, Move: t.move}
	}
	t.batch = s.vault.NewTransferBatch(requests)
	s.checkPaste()
}

func (s *View) checkPaste() {
	t := &s.transfer
	t.busy = true
	request, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	batch := t.batch
	var result service.TransferCheckResult
	// Complete preflight for the entire batch before publishing any entry.
	s.deps.RunOperation.Execute(s.deps.RunPrompted, func(ctx context.Context) error {
		ctx, stop := operationContext(ctx, request)
		defer stop()
		if err := request.Err(); err != nil {
			return err
		}
		var err error
		result, err = batch.Check(ctx)
		return err
	}, func(err error) {
		canceled := request.Err() != nil
		cancel()
		if t.batch != batch {
			return
		}
		t.cancel = nil
		t.busy = false
		if canceled {
			return
		}
		t.index = result.Index
		if errors.Is(err, vault.ErrConflict) {
			t.conflict = true
			t.rename = false
			t.editor.Sync(t.names[t.index])
			return
		}
		if err != nil {
			s.notify(shared.Error, storeErrorMessage(err))
			return
		}
		if result.Requirements.ChangesOwnership {
			t.ownershipDialog = shared.NewConfirmation(shared.ConfirmationOptions{Title: "Transfer ownership", Message: "Pasting these personal items transfers ownership to the destination organization. Moving them back to personal ownership is not supported.", ConfirmLabel: "transfer", OnConfirm: func() {
				t.ownershipDialog = nil
				t.consent = batch.Consent()
				s.executePaste()
			}, OnCancel: func() { t.ownershipDialog = nil }})
			return
		}
		s.executePaste()
	})
}

func (s *View) executePaste() {
	t := &s.transfer
	t.busy = true
	request, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	batch, consent := t.batch, t.consent
	var result service.TransferResult
	s.progress("Pasting entries…")
	s.deps.RunOperation.Execute(s.deps.RunPrompted, func(ctx context.Context) error {
		ctx, stop := operationContext(ctx, request)
		defer stop()
		if err := request.Err(); err != nil {
			return err
		}
		var err error
		result, err = batch.Execute(ctx, consent, request)
		return err
	}, func(err error) {
		canceled := request.Err() != nil
		cancel()
		if t.batch != batch {
			return
		}
		t.cancel = nil
		t.busy = false
		completed := 0
		var warning error
		for _, item := range result.Items {
			if item.Status == service.TransferCompleted {
				completed++
			}
			if item.Warning != nil {
				warning = item.Warning
			}
		}
		if t.move {
			var remaining []vault.Node
			for i, node := range t.nodes {
				if i >= len(result.Items) || result.Items[i].Status != service.TransferCompleted {
					remaining = append(remaining, node)
				} else {
					delete(s.marks, markID(node))
				}
			}
			t.setNodes(remaining)
		}
		if canceled {
			t.blocked = true
			return
		}
		if err != nil {
			// A remote mutation may have succeeded before its response was lost.
			// Keep unfinished references, but require explicit restaging after review.
			t.blocked = result.RetryBlocked
			s.Refresh()
			s.notify(shared.Error, pasteSummary(completed)+"; "+storeErrorMessage(err))
			return
		}
		s.Reconcile(pasteSummary(completed))
		if warning != nil {
			s.notify(shared.Warning, storeErrorMessage(warning))
		}
	})
}

func pasteSummary(count int) string {
	if count == 1 {
		return "Pasted 1 item"
	}
	return fmt.Sprintf("Pasted %d items", count)
}

func (s *View) handleTransferKey(event *tcell.EventKey) {
	if s.transfer.ownershipDialog != nil {
		s.transfer.ownershipDialog.HandleKey(event)
		return
	}
	if s.renameTarget != nil {
		s.handleRenameKey(event)
		return
	}
	t := &s.transfer
	if event.Key() == tcell.KeyEscape {
		if t.cancel != nil {
			t.cancel()
		}
		t.conflict = false
		return
	}
	if !t.conflict {
		return
	}
	if t.rename {
		if event.Key() == tcell.KeyEnter {
			name := t.editor.Value()
			if name == "" || (vault.Path{name}).Validate() != nil {
				return
			}
			if err := t.batch.Rename(t.index, name); err != nil {
				return
			}
			t.names[t.index] = name
			t.conflict = false
			s.checkPaste()
			return
		}
		_, _ = t.editor.HandleKey(event, input.Options{MaxBytes: 255})
		return
	}
	if event.Key() == tcell.KeyRune {
		switch event.Rune() {
		case 'r':
			t.rename = true
		case 's':
			if err := t.batch.Skip(t.index); err != nil {
				return
			}
			t.conflict = false
			s.checkPaste()
		}
	}
}

func (s *View) drawTransfer(screen tcell.Screen, frame shared.Frame) {
	if s.transfer.ownershipDialog != nil {
		s.transfer.ownershipDialog.Draw(screen, frame)
		return
	}
	if s.renameTarget != nil {
		s.drawRename(screen, frame)
		return
	}
	t := &s.transfer
	if !t.conflict {
		return
	}
	screen.HideCursor()
	r := shared.CenteredPanel(frame.Viewport, min(64, max(0, frame.Viewport.W-2)), 8)
	shared.Panel{Bounds: r, Title: "Paste conflict", Border: frame.Palette.Focus, Background: frame.Palette.Surface}.Draw(screen, func(content shared.Rect) {
		shared.PrintAt(screen, content.X, content.Y, shared.Truncate(t.names[t.index]+" already exists at destination", content.W), frame.Palette.Text)
		if t.rename {
			t.editor.Draw(screen, content.X, content.Y+2, content.W, 1, tcell.StyleDefault.Foreground(frame.Palette.Text).Background(frame.Palette.Surface), true, input.Options{MaxBytes: 255})
		}
		drawPopupActions(screen, r, s.conflictActions(), frame.Palette.Muted)
	})
}
