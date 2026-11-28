package tui

import (
	"context"
	"time"

	"lazypass/internal/task"
	"lazypass/internal/tui/shared"
	"lazypass/internal/vault"
)

const sessionIdleTimeout = 5 * time.Minute

func (s *screen) lockSessions() {
	if s.sessionLocking {
		return
	}
	s.sessionLocking = true
	s.vaultActivation++
	if s.sessionCancel != nil {
		s.sessionCancel()
	}
	s.finishUnlock(unlockReply{err: context.Canceled})
	if s.store != nil {
		s.store.Close()
	}
	if s.overlay != themeOverlay {
		s.overlay = noOverlay
	}
	for _, view := range s.vaultViews {
		if view != nil {
			view.Deactivate()
			view.ClearStagedTransfers()
		}
	}
	work := func() {
		s.lockProviders()
		if s.dispatch != nil {
			s.dispatch(s.operationContext, func() {
				s.sessionContext, s.sessionCancel = context.WithCancel(s.operationContext)
				s.sessionLocking = false
				s.lastActivity = time.Now()
				s.notify(shared.Info, "App-held vault sessions locked; external GPG-agent credentials are unchanged")
			})
		}
	}
	go work()
}

func (s *screen) lockProviders() {
	for _, item := range s.vaults {
		if locker, ok := item.Service.Provider.(vault.Locker); ok {
			locker.Lock()
		}
	}
}

func (s *screen) sessionLockTask() task.Task {
	return task.Task{ID: "session idle lock", Interval: time.Second, Run: func(ctx context.Context) error {
		s.dispatch(ctx, func() {
			if !s.sessionLocking && !s.lastActivity.IsZero() && time.Since(s.lastActivity) >= sessionIdleTimeout {
				s.lockSessions()
			}
		})
		return nil
	}}
}
