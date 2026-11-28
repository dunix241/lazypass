package generator

import (
	"math"
	"strings"
	"testing"
)

func TestDefaultsValid(t *testing.T) {
	if err := Defaults().Validate(); err != nil {
		t.Fatalf("defaults must be valid: %v", err)
	}
}

func TestCustomAlphabetDeduplicationAndConservativeEntropy(t *testing.T) {
	o := Options{Length: 4, Symbols: true, SymbolSet: "aaaa"}
	if o.Pool() != "a" || o.EntropyBits() != 0 {
		t.Fatal("duplicates inflate entropy")
	}
	if got, err := o.Generate(); err != nil || got != "aaaa" {
		t.Fatal("deduplicated generation failed")
	}
	o.SymbolSet = "aabb"
	if math.Abs(o.EntropyBits()-4) > 1e-9 {
		t.Fatal("binary alphabet bound incorrect")
	}
	o = Options{Length: 4, Upper: true, Lower: true, Numbers: true, Symbols: true, SymbolSet: "A"}
	want := math.Log2(26) + math.Log2(26) + math.Log2(10)
	if math.Abs(o.EntropyBits()-want) > 1e-9 {
		t.Fatal("guaranteed class entropy overestimated")
	}
}

func TestCustomAlphabetRejectsUnsafeAndEmptyEffectivePools(t *testing.T) {
	for _, alphabet := range []string{" ", "a\n", "a\x1b", "a\x00", "é", "\xff", "Il1O0"} {
		o := Options{Length: 8, Symbols: true, SymbolSet: alphabet, ExcludeAmbiguous: true}
		if o.Validate() == nil || o.EntropyBits() != 0 {
			t.Fatal("unsafe/effectively empty alphabet accepted")
		}
		if _, err := o.Generate(); err == nil {
			t.Fatal("unsafe generation accepted")
		}
	}
}

func TestValidateLengthBounds(t *testing.T) {
	for _, l := range []int{0, 1, 3, 257, 1000} {
		o := Defaults()
		o.Length = l
		if err := o.Validate(); err == nil {
			t.Fatalf("length %d should fail validation", l)
		}
	}
	for _, l := range []int{4, 20, 50, 51, 256} {
		o := Defaults()
		o.Length = l
		if err := o.Validate(); err != nil {
			t.Fatalf("length %d should pass: %v", l, err)
		}
	}
}

func TestValidateNeedsOneClass(t *testing.T) {
	o := Defaults()
	o.Upper, o.Lower, o.Numbers, o.Symbols = false, false, false, false
	if err := o.Validate(); err == nil {
		t.Fatal("all classes disabled should fail")
	}
}

func TestGenerateLengthAndCharset(t *testing.T) {
	o := Defaults()
	o.Length = 32
	pw, err := o.Generate()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(pw) != 32 {
		t.Fatalf("got len %d, want 32", len(pw))
	}
	pool := o.Pool()
	for i := 0; i < len(pw); i++ {
		if !strings.ContainsRune(pool, rune(pw[i])) {
			t.Fatalf("char %q not in pool", pw[i])
		}
	}
}

func TestGenerateGuaranteesEachClass(t *testing.T) {
	o := Options{Length: 20, Upper: true, Lower: true, Numbers: true, Symbols: true, SymbolSet: DefaultSymbols}
	for i := 0; i < 50; i++ {
		pw, err := o.Generate()
		if err != nil {
			t.Fatalf("generate: %v", err)
		}
		if !strings.ContainsAny(pw, upperLetters) {
			t.Fatal("missing uppercase")
		}
		if !strings.ContainsAny(pw, lowerLetters) {
			t.Fatal("missing lowercase")
		}
		if !strings.ContainsAny(pw, digits) {
			t.Fatal("missing digit")
		}
	}
}

func TestExcludeAmbiguous(t *testing.T) {
	o := Defaults()
	o.ExcludeAmbiguous = true
	o.Length = 64
	pw, err := o.Generate()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if strings.ContainsAny(pw, ambiguous) {
		t.Fatalf("ambiguous char found in %q", pw)
	}
}

func TestLongLengthNoCap(t *testing.T) {
	// Regression for LastPass 50-char limit: we must support >50.
	o := Defaults()
	o.Length = 200
	pw, err := o.Generate()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(pw) != 200 {
		t.Fatalf("got len %d, want 200", len(pw))
	}
}

func TestEntropyAndStrength(t *testing.T) {
	o := Defaults()
	if bits := o.EntropyBits(); bits <= 0 {
		t.Fatalf("entropy must be positive, got %v", bits)
	}
	if got := StrengthLabel(20); got != "Weak" {
		t.Fatalf("got %q want Weak", got)
	}
	if got := StrengthLabel(100); got != "Strong" {
		t.Fatalf("got %q want Strong", got)
	}
}

func BenchmarkGenerate(b *testing.B) {
	o := Defaults()
	o.Length = 32
	for i := 0; i < b.N; i++ {
		if _, err := o.Generate(); err != nil {
			b.Fatal(err)
		}
	}
}

// For every supported bound, all outcomes must have the same number of
// accepted input bytes. Tail bytes must be discarded, not reduced modulo n.
func TestRandomIndexUniformForAllByteBounds(t *testing.T) {
	for n := 1; n <= 256; n++ {
		counts := make([]int, n)
		for x := range 256 {
			r := randomBytes{left: 2, buf: [64]byte{0, byte(x)}}
			j, err := r.index(n)
			if err != nil || j < 0 || j >= n {
				t.Fatalf("invalid index for bound %d", n)
			}
			if r.left != 0 {
				counts[j]++
			}
		}
		for _, count := range counts {
			if count != 256/n {
				t.Fatalf("biased draw for bound %d", n)
			}
		}
	}
}
