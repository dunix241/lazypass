// Package generator is pure password generation with no UI deps.
// Uses crypto/rand with rejection sampling (no modulo bias) and guarantees
// at least one char from each enabled class when possible.
package generator

import (
	"crypto/rand"
	"errors"
	"io"
	"math"
	"strings"
)

const (
	MinLength = 4
	MaxLength = 256

	DefaultLength  = 20
	DefaultSymbols = "!@#$%^&*()-_=+[]{}<>?"

	upperLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowerLetters = "abcdefghijklmnopqrstuvwxyz"
	digits       = "0123456789"
	ambiguous    = "Il1O0"
)

// Options describes what to generate. SymbolSet is used only when Symbols=true.
type Options struct {
	Length           int
	Upper            bool
	Lower            bool
	Numbers          bool
	Symbols          bool
	SymbolSet        string
	ExcludeAmbiguous bool
}

// Defaults matches REQUIREMENTS: 20 chars, upper+lower+numbers, no symbols.
func Defaults() Options {
	return Options{
		Length:           DefaultLength,
		Upper:            true,
		Lower:            true,
		Numbers:          true,
		Symbols:          false,
		SymbolSet:        DefaultSymbols,
		ExcludeAmbiguous: false,
	}
}

// Validate ensures length and at least one class.
func (o Options) Validate() error {
	if o.Length < MinLength || o.Length > MaxLength {
		return errors.New("length must be between 4 and 256")
	}
	if !o.Upper && !o.Lower && !o.Numbers && !o.Symbols {
		return errors.New("at least one character class must be enabled")
	}
	if o.Symbols && o.SymbolSet == "" {
		return errors.New("symbol set must not be empty when symbols are enabled")
	}
	if o.Symbols {
		for _, b := range []byte(o.SymbolSet) {
			if b < '!' || b > '~' {
				return errors.New("symbol set must contain printable ASCII characters without spaces")
			}
		}
		if o.ExcludeAmbiguous && strings.Trim(o.SymbolSet, ambiguous) == "" {
			return errors.New("symbol set is empty after ambiguous filtering")
		}
	}
	return nil
}

// Pool returns the effective character pool after ambiguous filtering.
func (o Options) Pool() string {
	return unique(strings.Join(o.enabledPools(), ""))
}

// EntropyBits is a conservative min-entropy lower bound before shuffling.
// Shuffling is a mixture of permutations and cannot increase maximum outcome
// probability. No shuffle entropy is credited, even for overlapping classes.
func (o Options) EntropyBits() float64 {
	if o.Validate() != nil {
		return 0
	}
	classes := o.enabledPools()
	pool := unique(strings.Join(classes, ""))
	bits := float64(o.Length-len(classes)) * math.Log2(float64(len(pool)))
	for _, class := range classes {
		bits += math.Log2(float64(len(class)))
	}
	return bits
}

// StrengthLabel mirrors REQUIREMENTS thresholds.
func StrengthLabel(bits float64) string {
	switch {
	case bits < 40:
		return "Weak"
	case bits < 60:
		return "Fair"
	case bits < 80:
		return "Good"
	default:
		return "Strong"
	}
}

// Generate creates one password. Guarantees one char per enabled class
// when Length >= number of enabled classes.
func (o Options) Generate() (string, error) {
	var password string
	err := o.GenerateBatch(1, func(value string) error { password = value; return nil })
	return password, err
}

// GenerateBatch prepares the alphabets once and retains no previous passwords.
func (o Options) GenerateBatch(count int, emit func(string) error) error {
	if count < 1 {
		return errors.New("count must be at least 1")
	}
	if err := o.Validate(); err != nil {
		return err
	}
	classes := o.enabledPools()
	pool := unique(strings.Join(classes, ""))
	out := make([]byte, o.Length)
	defer clear(out)
	var random randomBytes
	defer clear(random.buf[:])
	for range count {
		// Valid lengths (4..256) always fit every enabled class.
		for i := range out {
			alphabet := pool
			if i < len(classes) {
				alphabet = classes[i]
			}
			j, err := random.index(len(alphabet))
			if err != nil {
				return err
			}
			out[i] = alphabet[j]
		}
		for i := len(out) - 1; i > 0; i-- {
			j, err := random.index(i + 1)
			if err != nil {
				return err
			}
			out[i], out[j] = out[j], out[i]
		}
		if err := emit(string(out)); err != nil {
			return err
		}
	}
	return nil
}

func (o Options) enabledPools() []string {
	var pools []string
	if o.Upper {
		pools = append(pools, stripAmbiguous(upperLetters, o.ExcludeAmbiguous))
	}
	if o.Lower {
		pools = append(pools, stripAmbiguous(lowerLetters, o.ExcludeAmbiguous))
	}
	if o.Numbers {
		pools = append(pools, stripAmbiguous(digits, o.ExcludeAmbiguous))
	}
	if o.Symbols {
		pools = append(pools, unique(stripAmbiguous(o.SymbolSet, o.ExcludeAmbiguous)))
	}
	return pools
}

func unique(text string) string {
	var seen [256]bool
	result := make([]byte, 0, min(len(text), 256))
	for i := 0; i < len(text); i++ {
		if !seen[text[i]] {
			seen[text[i]] = true
			result = append(result, text[i])
		}
	}
	return string(result)
}

func stripAmbiguous(s string, strip bool) string {
	if !strip {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(ambiguous, s[i]) < 0 {
			out = append(out, s[i])
		}
	}
	return string(out)
}

type randomBytes struct {
	buf  [64]byte
	left int
}

// Reject the incomplete final group: every index in [0,n) then has exactly
// floor(256/n) possible source bytes, for both alphabet draws and shuffle steps.
func (r *randomBytes) index(n int) (int, error) {
	if n < 1 || n > 256 {
		return 0, errors.New("random index outside byte range")
	}
	limit := 256 - 256%n
	for {
		if r.left == 0 {
			if _, err := io.ReadFull(rand.Reader, r.buf[:]); err != nil {
				return 0, err
			}
			r.left = len(r.buf)
		}
		r.left--
		if x := int(r.buf[r.left]); x < limit {
			return x % n, nil
		}
	}
}
