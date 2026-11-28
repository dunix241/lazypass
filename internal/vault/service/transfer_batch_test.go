package service

import (
	"context"
	"errors"
	"testing"

	"lazypass/internal/vault"
)

type preflightProvider struct {
	entryTransferProvider
	prompt string
	checks []string
}

func (p *preflightProvider) CheckTransfer(_ context.Context, source, destination vault.Path, name string, move bool) error {
	p.checks = append(p.checks, name)
	if name == p.prompt {
		return vault.ErrPromptRequired
	}
	return nil
}

func (*preflightProvider) ChangesOwnership(_ context.Context, source, destination vault.Path, move bool) (bool, error) {
	return move && source.String() == "personal", nil
}

func batchRequests() []TransferRequest {
	return []TransferRequest{
		{Source: vault.Node{Path: vault.Path{"personal"}, Kind: vault.EntryNode}, Destination: vault.Path{"target"}, Name: "one", Move: true},
		{Source: vault.Node{Path: vault.Path{"other"}, Kind: vault.EntryNode}, Destination: vault.Path{"target"}, Name: "two", Move: true},
	}
}

func TestTransferBatchPromptRetryRetainsCursorAndOwnership(t *testing.T) {
	p := &preflightProvider{prompt: "two"}
	requests := batchRequests()
	b := (Service{Provider: p}).NewTransferBatch(requests)
	requests[0].Source.Path[0] = "changed"
	requests[0].Destination[0] = "changed"
	requests[0].Name = "changed"
	result, err := b.Check(context.Background())
	if !errors.Is(err, vault.ErrPromptRequired) || result.Index != 1 || !result.Requirements.ChangesOwnership {
		t.Fatalf("prompt check: %#v %v", result, err)
	}
	p.prompt = ""
	result, err = b.Check(context.Background())
	if err != nil || result.Index != 2 || !result.Requirements.ChangesOwnership {
		t.Fatalf("retry check: %#v %v", result, err)
	}
	if len(p.checks) != 3 || p.checks[0] != "one" || p.checks[1] != "two" || p.checks[2] != "two" {
		t.Fatal("retry restarted completed preflight or request aliases input")
	}
	if b.requests[0].Destination.String() != "target" || len(p.calls) != 0 {
		t.Fatal("destination aliased or preflight mutated provider")
	}
}

func TestTransferBatchConflictEditsRecheckAndClearRequirements(t *testing.T) {
	p := &preflightProvider{}
	requests := batchRequests()
	requests[1].Name = "one"
	b := (Service{Provider: p}).NewTransferBatch(requests)
	result, err := b.Check(context.Background())
	if !errors.Is(err, vault.ErrConflict) || result.Index != 1 || len(p.checks) != 1 {
		t.Fatalf("duplicate was not rejected before provider check: %#v %v", result, err)
	}
	if err := b.Rename(1, "renamed"); err != nil {
		t.Fatal(err)
	}
	result, err = b.Check(context.Background())
	if err != nil || !result.Requirements.ChangesOwnership || len(p.checks) != 3 {
		t.Fatal("rename did not revalidate entire batch")
	}
	if err := b.Skip(0); err != nil {
		t.Fatal(err)
	}
	result, err = b.Check(context.Background())
	if err != nil || result.Requirements.ChangesOwnership || len(p.calls) != 0 {
		t.Fatal("skipped ownership requirement retained or preflight mutated provider")
	}
	if !errors.Is(b.Rename(1, "nested/name"), vault.ErrInvalidPath) || !errors.Is(b.Skip(99), vault.ErrInvalidPath) {
		t.Fatal("invalid edits accepted")
	}
}

func TestTransferBatchCancellationDoesNotAdvanceOrQuery(t *testing.T) {
	p := &preflightProvider{}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := b.Check(ctx)
	if !errors.Is(err, context.Canceled) || result.Index != 0 || len(p.checks) != 0 {
		t.Fatal("cancelled batch queried provider or advanced")
	}
}

type executionProvider struct {
	preflightProvider
	run       func(string) error
	mutations []string
}

func (p *executionProvider) Transfer(_ context.Context, source, destination vault.Path, name string, move bool) error {
	p.mutations = append(p.mutations, name)
	return p.run(name)
}

func TestTransferBatchExecutionRequiresCheckAndConsent(t *testing.T) {
	p := &executionProvider{run: func(string) error { return nil }}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Execute(context.Background(), b.Consent()); !errors.Is(err, ErrTransferNotChecked) {
		t.Fatal("unchecked execution accepted")
	}
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Execute(context.Background(), TransferConsent{}); !errors.Is(err, ErrTransferConsent) || len(p.mutations) != 0 {
		t.Fatal("ownership mutation without consent")
	}
	if err := b.Rename(1, "renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Execute(context.Background(), b.Consent()); !errors.Is(err, ErrTransferNotChecked) {
		t.Fatal("edited batch retained approval")
	}
}

func TestTransferBatchExecutionPromptRetryKeepsReceipts(t *testing.T) {
	prompt := true
	p := &executionProvider{run: func(name string) error {
		if name == "two" && prompt {
			return vault.ErrPromptRequired
		}
		if name == "one" {
			return vault.SavedWarning{}
		}
		return nil
	}}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	consent := b.Consent()
	result, err := b.Execute(context.Background(), consent)
	if !errors.Is(err, vault.ErrPromptRequired) || result.Items[0].Status != TransferCompleted || result.Items[0].Warning == nil || result.RetryBlocked {
		t.Fatal("prompt lost earlier completed warning")
	}
	result.Items[0].Status = TransferUncertain
	prompt = false
	result, err = b.Execute(context.Background(), consent)
	if err != nil || result.Items[0].Status != TransferCompleted || result.Items[1].Status != TransferCompleted || len(p.mutations) != 3 || p.mutations[2] != "two" {
		t.Fatal("retry repeated successful mutation or result aliased batch")
	}
	if _, err := b.Execute(context.Background(), consent); err != nil || len(p.mutations) != 3 {
		t.Fatal("completed batch replayed")
	}
	if !errors.Is(b.Skip(0), ErrTransferStarted) || !errors.Is(b.Rename(0, "new"), ErrTransferStarted) {
		t.Fatal("executing batch editable")
	}
}

func TestTransferBatchUncertainMutationCannotReplay(t *testing.T) {
	failure := errors.New("lost response")
	p := &executionProvider{run: func(name string) error {
		if name == "two" {
			return failure
		}
		return nil
	}}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		result, err := b.Execute(context.Background(), b.Consent())
		if !errors.Is(err, failure) || !result.RetryBlocked || result.Items[0].Status != TransferCompleted || result.Items[1].Status != TransferUncertain {
			t.Fatal("uncertainty lost")
		}
	}
	if len(p.mutations) != 2 {
		t.Fatal("uncertain mutation replayed")
	}
}

func TestTransferBatchCancellationRetainsConfirmedCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &executionProvider{run: func(string) error { cancel(); return nil }}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Check(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := b.Execute(ctx, b.Consent())
	if !errors.Is(err, context.Canceled) || result.Items[0].Status != TransferCompleted || result.Items[1].Status != TransferUnattempted || len(p.mutations) != 1 {
		t.Fatal("cancellation lost receipt or started later mutation")
	}
}

func TestTransferBatchSkippedAndRejectedItemsDoNotMutate(t *testing.T) {
	p := &executionProvider{run: func(string) error { return vault.ErrConflict }}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if err := b.Skip(0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		result, err := b.Execute(context.Background(), TransferConsent{})
		if !errors.Is(err, vault.ErrConflict) || result.RetryBlocked || result.Items[0].Status != TransferSkipped || result.Items[1].Status != TransferRejected {
			t.Fatal("skip or definitive rejection misclassified")
		}
	}
	if len(p.mutations) != 1 || p.mutations[0] != "two" {
		t.Fatal("skipped or rejected mutation replayed")
	}
}

func TestTransferBatchCancellationDuringMutationIsUncertain(t *testing.T) {
	p := &executionProvider{run: func(string) error { return context.Canceled }}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := b.Execute(context.Background(), b.Consent())
	if !errors.Is(err, context.Canceled) || !result.RetryBlocked || result.Items[0].Status != TransferUncertain || result.Items[1].Status != TransferUnattempted {
		t.Fatal("in-flight cancellation treated as safe to retry")
	}
}

func TestTransferBatchChecksOriginalCancellationBetweenItems(t *testing.T) {
	request, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &executionProvider{run: func(string) error { cancel(); return nil }}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := b.Execute(context.Background(), b.Consent(), request)
	if !errors.Is(err, context.Canceled) || result.Items[0].Status != TransferCompleted || result.Items[1].Status != TransferUnattempted || len(p.mutations) != 1 {
		t.Fatal("original cancellation did not stop next transfer")
	}
}

func TestTransferConsentCannotApproveEditedCheckedBatch(t *testing.T) {
	p := &executionProvider{run: func(string) error { return nil }}
	b := (Service{Provider: p}).NewTransferBatch(batchRequests())
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	old := b.Consent()
	if err := b.Rename(1, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Execute(context.Background(), old); !errors.Is(err, ErrTransferConsent) || len(p.mutations) != 0 {
		t.Fatal("old approval survived edited revision")
	}
	if _, err := b.Execute(context.Background(), b.Consent()); err != nil {
		t.Fatal(err)
	}
}

func TestTransferConsentBoundToCheckedBatch(t *testing.T) {
	p := &executionProvider{run: func(string) error { return nil }}
	s := Service{Provider: p}
	a, b := s.NewTransferBatch(batchRequests()), s.NewTransferBatch(batchRequests())
	early := b.Consent()
	for _, batch := range []*TransferBatch{a, b} {
		if _, err := batch.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, consent := range []TransferConsent{early, a.Consent()} {
		if _, err := b.Execute(t.Context(), consent); !errors.Is(err, ErrTransferConsent) || len(p.mutations) != 0 {
			t.Fatal("consent did not belong to this checked batch")
		}
	}
}

func TestTransferBatchAllowsSameNameInDifferentDestinations(t *testing.T) {
	requests := batchRequests()
	requests[1].Name, requests[1].Destination = requests[0].Name, vault.Path{"another"}
	b := (Service{Provider: &preflightProvider{}}).NewTransferBatch(requests)
	if _, err := b.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
}
