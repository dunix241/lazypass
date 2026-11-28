package vault

import (
	"context"
	"errors"
	"fmt"

	"lazypass/internal/debug"
	"lazypass/internal/tui/shared"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"

	"github.com/gdamore/tcell/v2"
)

func (s *View) cancelDelete() {
	if s.deleteCancel != nil {
		s.deleteCancel()
		s.deleteCancel = nil
		s.deleting = false
	}
	s.deleteTarget, s.deleteDialog, s.deletePlan = nil, nil, nil
	s.deleteGeneration++
}

// CancelDelete cancels preparation or execution when leaving a vault. Confirmed
// provider writes are not rolled back; their late presentation is suppressed.
func (s *View) CancelDelete() { s.cancelDelete() }

func (s *View) openDelete() {
	if len(s.marks) > 0 {
		s.openMarkedDelete()
		return
	}
	if s.deleting {
		return
	}

	node, ok := s.selectedVaultNode()
	if !ok || s.isVaultParentNode(node) || len(node.Path) == 0 {
		return
	}
	if node.Protected {
		s.notify(shared.Warning, "This location cannot be deleted")
		return
	}

	if !s.vault.Operations().Delete {
		s.notify(shared.Warning, "Deletion unavailable")
		return
	}

	node.Path = append(vault.Path(nil), node.Path...)
	s.deleteTarget = &node
	s.deletePlan = nil
	s.deleteGeneration++
	options := s.deleteConfirmationOptions(node)
	dialog := shared.NewConfirmation(options)
	s.deleteDialog = dialog

	s.prepareDelete(node, dialog)
}

func (s *View) deleteConfirmationOptions(node vault.Node) shared.ConfirmationOptions {
	options := shared.ConfirmationOptions{
		Title:       "Delete entry " + node.Name,
		Message:     "Deletes this entry from the vault",
		Destructive: true,
		OnConfirm:   s.performDelete,
		OnCancel:    s.cancelDelete,
	}

	if node.Shared {
		options.Title = "Delete shared entry " + node.Name
		options.Message = "Deletes this item from every collection"
	}
	if node.Kind == vault.FolderNode {
		options.Title = "Delete folder " + node.Name
		options.Message = "Moves all contents, including subfolders, to Unorganized. No entries will be deleted."
		if s.deleteRecursive {
			options.Title = "Delete folder recursively " + node.Name
			options.Message = "Deletes this folder and all entries beneath it"
		}
		options.RequireText = node.Name
		options.ConfirmLabel = "delete"
	}

	return options
}

func (s *View) prepareDelete(node vault.Node, dialog *shared.Confirmation) {
	generation := s.deleteGeneration
	s.deleting, dialog.Busy = true, true
	dialog.Options.Message = "Preparing deletion…"

	recursive := s.deleteRecursive
	request, cancel := context.WithCancel(context.Background())
	s.deleteCancel = cancel
	var plan service.PreparedDeletion
	s.deps.RunOperation.Execute(s.deps.RunPrompted, func(ctx context.Context) error {
		if err := request.Err(); err != nil {
			return err
		}
		ctx, stop := operationContext(ctx, request)
		defer stop()
		var err error
		plan, err = s.vault.PrepareDeletion(ctx, node, recursive)
		return err
	}, func(err error) {
		canceled := request.Err() != nil
		cancel()
		if generation != s.deleteGeneration || s.deleteDialog != dialog {
			return
		}
		s.deleting = false
		s.deleteCancel = nil
		if canceled {
			return
		}

		dialog.Busy = false
		if err != nil {
			s.cancelDelete()
			s.notify(shared.Error, storeErrorMessage(err))
			return
		}

		s.deletePlan = &plan
		switch plan.Scope() {
		case service.RemoveCollectionScope:
			dialog.Options.Message = "Removes this collection only. Entries and nested collections are preserved."
		case service.DeletePlannedScope:
			containers, entries := plan.Counts()
			dialog.Options.Message = fmt.Sprintf("Deletes %d collections and %d entries. Shared entries are deleted from every collection.", containers, entries)
		default:
			dialog.Options.Message = s.deleteConfirmationOptions(node).Message
		}
	})
}

func (s *View) handleDeleteKey(event *tcell.EventKey) {
	if s.deleteDialog != nil {
		s.deleteDialog.HandleKey(event)
	}
}

func (s *View) PasteConfirmation(text string) {
	if s.deleteDialog != nil {
		s.deleteDialog.Paste(text)
	}
}

func (s *View) performDelete() {
	if s.deleteTarget == nil || s.deletePlan == nil || s.deleting {
		return
	}

	plan := *s.deletePlan
	s.cancelDelete()
	s.deleting = true
	generation := s.deleteGeneration
	request, cancel := context.WithCancel(context.Background())
	s.deleteCancel = cancel
	s.progress("Deleting…")

	s.deps.RunOperation.Execute(s.deps.RunPrompted, func(ctx context.Context) error {
		if err := request.Err(); err != nil {
			return err
		}
		ctx, stop := operationContext(ctx, request)
		defer stop()
		return s.vault.DeletePrepared(ctx, plan)
	}, func(err error) {
		canceled := request.Err() != nil
		cancel()
		if generation != s.deleteGeneration {
			return
		}
		s.deleting = false
		s.deleteCancel = nil
		if canceled {
			return
		}

		var saved vault.SavedWarning
		if err != nil && !errors.As(err, &saved) {
			s.Refresh()
			debug.Failure("vault delete", vaultFailureCause(err))
			message := "Delete failed"
			if errors.Is(err, vault.ErrUnsupported) {
				message = "Deletion unavailable"
			}
			var diagnostic vault.Diagnostic
			if errors.As(err, &diagnostic) {
				message = diagnostic.UserMessage()
			}
			s.notify(shared.Error, message)
			return
		}
		s.Reconcile("Deleted from vault")
		if err != nil {
			s.notify(shared.Warning, storeErrorMessage(err))
		}
	})
}

func (s *View) drawDelete(screen tcell.Screen, frame shared.Frame) {
	if s.deleteDialog != nil {
		s.deleteDialog.Draw(screen, frame)
	}
}
