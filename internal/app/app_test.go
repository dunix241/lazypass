package app

import (
	"context"
	"errors"
	"io"
	"math"
	"testing"

	"lazypass/internal/config"
)

func ptr[T any](value T) *T { return &value }

func TestResolveAppliesOnlyExplicitOverrides(t *testing.T) {
	saved := config.Defaults()
	saved.Length, saved.Symbols = 48, true
	resolved, err := Resolve(saved, Overrides{Length: ptr(128), Upper: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Length != 128 || resolved.Upper || !resolved.Lower || !resolved.Numbers || !resolved.Symbols {
		t.Fatalf("unexpected resolved options: %+v", resolved)
	}
}

func TestResolveRejectsInvalidCombinedOptions(t *testing.T) {
	no := false
	_, err := Resolve(config.Defaults(), Overrides{Upper: &no, Lower: &no, Numbers: &no, Symbols: &no})
	if err == nil {
		t.Fatal("expected empty character set error")
	}
}

func TestGenerateReturnsRequestedMetadata(t *testing.T) {
	opts, err := Resolve(config.Defaults(), Overrides{Length: ptr(64)})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = Generate(t.Context(), opts, 3, func(result Result) error {
		n++
		if len(result.Password) != 64 || result.Length != 64 || result.EntropyBits <= 0 || result.Strength == "" {
			t.Fatal("incorrect password length or metadata")
		}
		return nil
	})
	if n != 3 || err != nil {
		t.Fatalf("got %d results: %v", n, err)
	}
}

func TestGenerateStopsStreaming(t *testing.T) {
	opts := config.Defaults().ToOptions()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := 0
	err := Generate(ctx, opts, math.MaxInt, func(Result) error { n++; cancel(); return nil })
	if n != 1 || !errors.Is(err, context.Canceled) {
		t.Fatal("generation ignored cancellation")
	}
	err = Generate(t.Context(), opts, math.MaxInt, func(Result) error { n++; return io.ErrClosedPipe })
	if n != 2 || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("generation continued after write failure")
	}
}
