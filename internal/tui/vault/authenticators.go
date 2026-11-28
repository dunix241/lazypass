package vault

import (
	"context"
	"errors"
	"time"

	"lazypass/internal/tui/shared"
	"lazypass/internal/vault"
	"lazypass/internal/vault/service"
)

const authenticatorCapacity = 256

const authenticatorValidityWidth = 3

type authenticatorRow struct {
	value  service.Authenticator
	retry  time.Time
	loaded bool
}

type authenticatorState struct {
	rows           map[string]authenticatorRow
	pending        map[string]context.CancelFunc
	generation     uint64
	promptDeclined bool
	card           shared.Rect
}

// ClearAuthenticators also rejects results already queued for UI dispatch.
func (s *View) ClearAuthenticators() {
	for _, cancel := range s.authenticators.pending {
		cancel()
	}
	s.authenticators = authenticatorState{
		generation: s.authenticators.generation + 1,
		card:       s.authenticators.card,
	}
}

// TickAuthenticators runs on UI dispatch; provider work runs in a single worker.
func (s *View) TickAuthenticators(ctx context.Context) {
	state := &s.authenticators
	concurrency := 1
	if provider, ok := s.vault.Provider.(interface{ AuthenticatorConcurrency() int }); ok {
		concurrency = max(1, min(4, provider.AuthenticatorConcurrency()))
	}
	if len(state.pending) >= concurrency || s.awaitingUnlock || s.loading || s.syncing || s.deleting || s.deps.Dispatch == nil || ctx.Err() != nil {
		return
	}
	if state.rows == nil {
		state.rows = make(map[string]authenticatorRow)
	}
	if state.pending == nil {
		state.pending = make(map[string]context.CancelFunc)
	}
	nodes := s.vaultDisplayNodes()
	_, limit, start := s.vaultListWindow(state.card)
	if limit <= 0 || len(nodes) == 0 {
		return
	}
	start = min(start, len(nodes))
	// Visible entries lead the queue; continue through the current result set.
	end := min(len(nodes), start+limit)
	now := time.Now()
	for _, candidates := range [][]vault.Node{nodes[start:end], nodes[:start], nodes[end:]} {
		for _, node := range candidates {
			if node.Kind != vault.EntryNode || (node.TypeKnown && node.EntryType != vault.LoginEntry) {
				continue
			}
			id := vault.NodeIdentity(node)
			if state.pending[id] != nil {
				continue
			}
			row, found := state.rows[id]
			if row.loaded {
				row.value.UpdateLocal(now)
				state.rows[id] = row
			}
			code, _ := row.value.Current(now)
			if found && (now.Before(row.retry) || code != "") {
				continue
			}
			if !found && len(state.rows) >= authenticatorCapacity {
				if !authenticatorVisible(id, nodes[start:end]) {
					continue
				}
				for cached := range state.rows {
					if !authenticatorVisible(cached, nodes[start:end]) {
						delete(state.rows, cached)
						break
					}
				}
			}
			work, cancel := context.WithCancel(vault.WithoutPrompt(ctx))
			state.pending[id] = cancel
			generation := state.generation
			provider := s.vault
			cache := s.cache
			path := append(vault.Path(nil), node.Path...)
			go func() {
				load := func(request context.Context) error {
					request = vault.WithExpectedObject(request, node.ObjectID)
					request = vault.WithExpectedScope(request, node.ObjectScope)
					var err error
					if row.loaded {
						err = provider.RefreshAuthenticator(request, path, &row.value)
					} else {
						row.value, err = provider.LoadAuthenticator(request, path)
					}
					if request.Err() == nil && work.Err() == nil && (err == nil || errors.Is(err, service.ErrEmptyCopy)) {
						_ = cache.MarkAuthenticator(node, err == nil)
					}
					return err
				}
				complete := func(err error) {
					defer cancel()
					if generation != s.authenticators.generation || work.Err() != nil {
						return
					}
					delete(s.authenticators.pending, id)
					if err == nil {
						s.markAuthenticator(id, true)
						row.loaded = true
						row.retry = time.Time{}
					} else {
						if errors.Is(err, service.ErrEmptyCopy) {
							s.markAuthenticator(id, false)
						}
						row.value = service.Authenticator{}
						row.loaded = false
						row.retry = time.Now().Add(authenticatorRetryDelay(err))
					}
					s.authenticators.rows[id] = row
					// Drain the queue without waiting a second between entries.
					s.TickAuthenticators(ctx)
				}
				err := load(work)
				s.deps.Dispatch(ctx, func() {
					if generation != s.authenticators.generation || work.Err() != nil {
						cancel()
						return
					}
					if errors.Is(err, vault.ErrPromptRequired) && !s.authenticators.promptDeclined && s.deps.RunOperation != nil {
						s.deps.RunOperation.Execute(s.deps.RunPrompted, func(request context.Context) error {
							request, stop := operationContext(request, work)
							defer stop()
							if work.Err() != nil {
								return context.Canceled
							}
							return load(request)
						}, func(err error) {
							if generation == s.authenticators.generation && err != nil {
								s.authenticators.promptDeclined = true
							}
							complete(err)
						})
						return
					}
					complete(err)
				})
			}()
			if len(state.pending) >= concurrency {
				return
			}
		}
	}
}

func authenticatorRetryDelay(err error) time.Duration {
	switch {
	case errors.Is(err, vault.ErrPromptRequired), errors.Is(err, vault.ErrLocked):
		return 2 * time.Second
	case errors.Is(err, service.ErrEmptyCopy), errors.Is(err, vault.ErrUnsupported):
		return 24 * time.Hour
	default:
		return time.Minute
	}
}

func authenticatorVisible(id string, nodes []vault.Node) bool {
	for _, node := range nodes {
		if vault.NodeIdentity(node) == id {
			return true
		}
	}
	return false
}

func (s *View) authenticatorChip(node vault.Node, card shared.Rect, now time.Time) (shared.Rect, string, int) {
	row := s.authenticators.rows[vault.NodeIdentity(node)]
	code, remaining := row.value.Current(now)
	if code == "" && node.HasAuthenticator && (row.retry.IsZero() || now.After(row.retry)) && card.W >= 24 {
		return shared.Rect{X: card.X + card.W - 2 - 10, W: 10, H: 1}, "Loading…", 0
	}
	if code == "" || card.W < len(code)+14 {
		return shared.Rect{}, "", 0
	}
	if len(code) == 6 || len(code) == 8 {
		half := len(code) / 2
		code = code[:half] + " " + code[half:]
	}
	validityWidth := 1 + authenticatorValidityWidth
	if card.W < len(code)+24 {
		validityWidth = 0
	}
	width := len(code) + 2
	return shared.Rect{X: card.X + card.W - 2 - validityWidth - width, W: width, H: 1}, code, remaining
}

func (s *View) markAuthenticator(id string, present bool) {
	for _, nodes := range [][]vault.Node{s.vaultNodes, s.searchNodes, s.cachedLocations[s.vaultPath.String()]} {
		for i := range nodes {
			if vault.NodeIdentity(nodes[i]) == id {
				nodes[i].HasAuthenticator = present
			}
		}
	}
}
