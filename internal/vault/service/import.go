package service

import (
	"context"
	"errors"

	"lazypass/internal/vault"
)

type ImportResult uint8

const (
	ImportNotAttempted ImportResult = iota
	ImportCreated
	ImportSavedWarning
	ImportConflict
	ImportUnavailable
	ImportUncertain
)

func (r ImportResult) Created() bool { return r == ImportCreated || r == ImportSavedWarning }

// ImportEntries never retries uncertain writes or rolls back confirmed creations.
func (s Service) ImportEntries(ctx context.Context, entries []vault.Entry, progress func(int)) []ImportResult {
	results := make([]ImportResult, len(entries))
	for i, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		results[i] = s.importEntry(ctx, entry)
		if progress != nil {
			progress(i + 1)
		}
	}
	return results
}

func (s Service) importEntry(ctx context.Context, entry vault.Entry) ImportResult {
	if err := s.CheckNewPath(ctx, entry.Path); err != nil {
		if ctx.Err() != nil {
			return ImportNotAttempted
		}
		if errors.Is(err, vault.ErrConflict) {
			return ImportConflict
		}
		return ImportUnavailable
	}
	if ctx.Err() != nil {
		return ImportNotAttempted
	}
	err := s.Create(ctx, entry)
	var warning vault.SavedWarning
	switch {
	case err == nil:
		return ImportCreated
	case errors.As(err, &warning):
		return ImportSavedWarning
	case errors.Is(err, vault.ErrConflict):
		return ImportConflict
	default:
		return ImportUncertain
	}
}
