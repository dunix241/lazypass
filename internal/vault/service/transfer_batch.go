package service

import (
	"context"
	"errors"
	"slices"

	"lazypass/internal/vault"
)

type TransferRequirements struct {
	ChangesOwnership bool
}

type TransferCheckResult struct {
	Index        int
	Requirements TransferRequirements
}

// TransferBatch owns preflight and execution state across sequential prompted
// retries. Its methods must not be called concurrently; editing is only allowed
// before execution begins.
type TransferBatch struct {
	service      Service
	requests     []TransferRequest
	skipped      []bool
	index        int
	targets      map[[2]string]struct{}
	requirements TransferRequirements
	checked      bool
	started      bool
	next         int
	items        []TransferItemResult
	terminal     error
	blocked      bool
	revision     uint64
}

var ErrTransferNotChecked = errors.New("transfer batch requires successful preflight")
var ErrTransferConsent = errors.New("transfer requires ownership confirmation")
var ErrTransferStarted = errors.New("transfer batch execution already started")

type TransferConsent struct {
	batch    *TransferBatch
	revision uint64
}

// Consent captures approval for the current immutable checked revision.
func (b *TransferBatch) Consent() TransferConsent {
	if !b.checked {
		return TransferConsent{}
	}
	return TransferConsent{batch: b, revision: b.revision}
}

type TransferItemStatus uint8

const (
	TransferUnattempted TransferItemStatus = iota
	TransferCompleted
	TransferSkipped
	TransferRejected
	TransferUncertain
)

type TransferItemResult struct {
	Status  TransferItemStatus
	Warning error
}

type TransferResult struct {
	Items        []TransferItemResult
	RetryBlocked bool
}

func (s Service) NewTransferBatch(requests []TransferRequest) *TransferBatch {
	requests = slices.Clone(requests)
	for i := range requests {
		requests[i].Source.Path = slices.Clone(requests[i].Source.Path)
		requests[i].Destination = slices.Clone(requests[i].Destination)
	}
	return &TransferBatch{service: s, requests: requests, skipped: make([]bool, len(requests)), items: make([]TransferItemResult, len(requests))}
}

func (b *TransferBatch) Rename(index int, name string) error {
	if b.started {
		return ErrTransferStarted
	}
	if index < 0 || index >= len(b.requests) || (vault.Path{name}).Validate() != nil {
		return vault.ErrInvalidPath
	}
	b.requests[index].Name = name
	b.resetCheck()
	return nil
}

func (b *TransferBatch) Skip(index int) error {
	if b.started {
		return ErrTransferStarted
	}
	if index < 0 || index >= len(b.requests) {
		return vault.ErrInvalidPath
	}
	b.skipped[index] = true
	b.resetCheck()
	return nil
}

func (b *TransferBatch) resetCheck() {
	b.revision++
	b.index = 0
	clear(b.targets)
	b.checked = false
	b.requirements = TransferRequirements{}
}

func (b *TransferBatch) Check(ctx context.Context) (TransferCheckResult, error) {
	if b.started {
		return TransferCheckResult{Index: b.index, Requirements: b.requirements}, ErrTransferStarted
	}
	err := b.check(ctx)
	b.checked = err == nil
	return TransferCheckResult{Index: b.index, Requirements: b.requirements}, err
}

func (b *TransferBatch) check(ctx context.Context) error {
	for ; b.index < len(b.requests); b.index++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if b.skipped[b.index] {
			continue
		}
		request := b.requests[b.index]
		// A name collision only matters within the same destination. Record
		// successful checks so a prompted retry doesn't conflict with itself.
		target := [2]string{request.Destination.String(), request.Name}
		if _, exists := b.targets[target]; exists {
			return vault.ErrConflict
		}
		changed, err := b.service.checkTransfer(ctx, request, true)
		if err != nil {
			return err
		}
		b.requirements.ChangesOwnership = b.requirements.ChangesOwnership || changed
		if b.targets == nil {
			b.targets = make(map[[2]string]struct{}, len(b.requests))
		}
		b.targets[target] = struct{}{}
	}
	return ctx.Err()
}

// Execute resumes the same batch after a prompt, retaining completion receipts.
// Any ambiguous mutation error permanently stops this batch; native provider
// recovery, rather than replaying the request, resolves uncertain writes.
func (b *TransferBatch) Execute(ctx context.Context, consent TransferConsent, guards ...context.Context) (TransferResult, error) {
	err := b.execute(ctx, consent, guards...)
	return TransferResult{Items: slices.Clone(b.items), RetryBlocked: b.blocked}, err
}

func (b *TransferBatch) execute(ctx context.Context, consent TransferConsent, guards ...context.Context) error {
	if b.terminal != nil {
		return b.terminal
	}
	if !b.checked {
		return ErrTransferNotChecked
	}
	if b.requirements.ChangesOwnership && (consent.batch != b || consent.revision != b.revision) {
		return ErrTransferConsent
	}
	b.started = true
	for ; b.next < len(b.requests); b.next++ {
		for _, guard := range guards {
			if err := guard.Err(); err != nil {
				b.terminal = err
				return err
			}
		}
		if b.skipped[b.next] {
			b.items[b.next].Status = TransferSkipped
			continue
		}
		if err := ctx.Err(); err != nil {
			b.terminal = err
			return err
		}
		err := b.service.Transfer(ctx, b.requests[b.next])
		switch {
		case vault.MutationCompleted(err):
			b.items[b.next] = TransferItemResult{Status: TransferCompleted, Warning: err}
		case errors.Is(err, vault.ErrPromptRequired):
			return err
		case errors.Is(err, vault.ErrConflict):
			b.items[b.next].Status = TransferRejected
			b.terminal = err
			return err
		default:
			b.items[b.next].Status = TransferUncertain
			b.blocked = true
			b.terminal = err
			return err
		}
	}
	return nil
}
