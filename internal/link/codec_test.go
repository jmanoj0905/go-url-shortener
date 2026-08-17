package link

import (
	"math/big"
	"math/rand"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for id := uint64(1); id < 400000; id++ {
		code := encode(id)
		if len(code) != codeLen {
			t.Fatalf("id %d gave code %q, want %d chars", id, code, codeLen)
		}
		got, err := decode(code)
		if err != nil {
			t.Fatalf("decode(%q) from id %d: %v", code, id, err)
		}
		if got != id {
			t.Fatalf("round trip: id %d -> %q -> %d", id, code, got)
		}
	}

	for _, id := range []uint64{1, MaxID / 2, MaxID - 2, MaxID - 1} {
		got, err := decode(encode(id))
		if err != nil || got != id {
			t.Fatalf("round trip near the top: id %d -> %d, err %v", id, got, err)
		}
	}
}

func TestNoTwoIDsShareACode(t *testing.T) {
	seen := make(map[string]uint64, 200000)
	for id := uint64(1); id < 200000; id++ {
		code := encode(id)
		if other, ok := seen[code]; ok {
			t.Fatalf("ids %d and %d both encode to %q", other, id, code)
		}
		seen[code] = id
	}
}

// The whole no-code-column design rests on this being a bijection, and that
// only holds if multiplier and inverse really are inverses mod 62^7.
func TestConstants(t *testing.T) {
	mod := new(big.Int).SetUint64(MaxID)
	m := new(big.Int).SetUint64(multiplier)
	inv := new(big.Int).SetUint64(inverse)

	if g := new(big.Int).GCD(nil, nil, m, mod); g.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("multiplier shares a factor with 62^7: gcd = %s", g)
	}
	got := new(big.Int).Mod(new(big.Int).Mul(m, inv), mod)
	if got.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("multiplier * inverse mod 62^7 = %s, want 1", got)
	}
	if want := new(big.Int).Exp(big.NewInt(62), big.NewInt(7), nil); want.Uint64() != MaxID {
		t.Fatalf("MaxID = %d, want 62^7 = %s", MaxID, want)
	}
}

// mulmod is the subtlest code here, so check it against math/big, which is
// definitely right.
func TestMulmod(t *testing.T) {
	big1 := func(v uint64) *big.Int { return new(big.Int).SetUint64(v) }
	check := func(a, b, m uint64) {
		t.Helper()
		want := new(big.Int).Mod(new(big.Int).Mul(big1(a), big1(b)), big1(m)).Uint64()
		if got := mulmod(a, b, m); got != want {
			t.Fatalf("mulmod(%d, %d, %d) = %d, want %d", a, b, m, got, want)
		}
	}

	max := ^uint64(0)
	check(max, max, max)
	check(max, max, MaxID)
	check(0, 12345, MaxID)
	check(MaxID-1, inverse, MaxID)

	r := rand.New(rand.NewSource(1))
	for i := 0; i < 200000; i++ {
		check(r.Uint64(), r.Uint64(), r.Uint64()|1)
	}
}

func TestDecodeRejectsJunk(t *testing.T) {
	bad := []string{"", "abc", "toolongcode", "abc-def", "abc def", "0000000", "aaaaaa/"}
	for _, code := range bad {
		if _, err := decode(code); err == nil {
			t.Errorf("decode(%q) should have failed", code)
		}
	}
}

// Cosmetic only. Codes are enumerable by design (see README) - this just
// checks they do not come out looking like 0000001, 0000002.
func TestCodesDoNotLookSequential(t *testing.T) {
	for id := uint64(1); id < 200000; id++ {
		if encode(id)[0] == encode(id + 1)[0] {
			t.Fatalf("ids %d and %d start with the same character", id, id+1)
		}
	}
}

func BenchmarkEncode(b *testing.B) {
	for i := 0; i < b.N; i++ {
		encode(uint64(i)%MaxID + 1)
	}
}

func BenchmarkDecode(b *testing.B) {
	code := encode(123456789)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		decode(code)
	}
}
