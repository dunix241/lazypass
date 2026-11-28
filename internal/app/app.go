// Package app owns transport-neutral password generation policy.
package app

import (
	"context"

	"lazypass/internal/config"
	"lazypass/internal/generator"
)

// Overrides contains only explicitly supplied option changes.
type Overrides struct {
	Length           *int
	Upper            *bool
	Lower            *bool
	Numbers          *bool
	Symbols          *bool
	SymbolSet        *string
	ExcludeAmbiguous *bool
}

// Result is generation metadata shared by CLI and TUI transports.
type Result struct {
	Password    string  `json:"password"`
	Length      int     `json:"length"`
	EntropyBits float64 `json:"entropyBits"`
	Strength    string  `json:"strength"`
}

// Resolve applies explicit overrides to saved options and validates the result.
func Resolve(saved config.Config, overrides Overrides) (generator.Options, error) {
	opts := saved.ToOptions()
	if overrides.Length != nil {
		opts.Length = *overrides.Length
	}
	if overrides.Upper != nil {
		opts.Upper = *overrides.Upper
	}
	if overrides.Lower != nil {
		opts.Lower = *overrides.Lower
	}
	if overrides.Numbers != nil {
		opts.Numbers = *overrides.Numbers
	}
	if overrides.Symbols != nil {
		opts.Symbols = *overrides.Symbols
	}
	if overrides.SymbolSet != nil {
		opts.SymbolSet = *overrides.SymbolSet
	}
	if overrides.ExcludeAmbiguous != nil {
		opts.ExcludeAmbiguous = *overrides.ExcludeAmbiguous
	}
	if err := opts.Validate(); err != nil {
		return generator.Options{}, err
	}
	return opts, nil
}

// Generate streams independent passwords with shared strength metadata.
func Generate(ctx context.Context, opts generator.Options, count int, emit func(Result) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bits := opts.EntropyBits()
	strength := generator.StrengthLabel(bits)
	return opts.GenerateBatch(count, func(password string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return emit(Result{Password: password, Length: opts.Length, EntropyBits: bits, Strength: strength})
	})
}
