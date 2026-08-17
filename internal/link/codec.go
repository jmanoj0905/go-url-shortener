package link

import (
	"errors"
	"math/bits"
	"strings"
)

const (
	alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	codeLen  = 7

	// MaxID is 62^7 - the number of codes 7 base62 characters can hold.
	MaxID uint64 = 3521614606208

	// multiplier is prime and bigger than 31, so it shares no factor with
	// 62^7 = 2^7 * 31^7. That makes multiplying by it a bijection, which is
	// the only reason we can get away with not storing the code.
	// Being prime on its own is not enough - 2 and 31 are prime too.
	multiplier uint64 = 2176357826647
	inverse    uint64 = 3314817421031
)

var errBadCode = errors.New("bad code")

// mulmod computes a*b mod m using 128 bits. A plain a*b would overflow:
// both operands here get close to 62^7, so the product needs about 85 bits.
// Div64 panics unless the high word is smaller than m, which is what hi%m
// is for.
func mulmod(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi%m, lo, m)
	return rem
}

func encode(id uint64) string {
	n := mulmod(id, multiplier, MaxID)
	out := make([]byte, codeLen)
	for i := codeLen - 1; i >= 0; i-- {
		out[i] = alphabet[n%62]
		n /= 62
	}
	return string(out)
}

func decode(code string) (uint64, error) {
	if len(code) != codeLen {
		return 0, errBadCode
	}
	var n uint64
	for i := 0; i < codeLen; i++ {
		d := strings.IndexByte(alphabet, code[i])
		if d < 0 {
			return 0, errBadCode
		}
		n = n*62 + uint64(d)
	}
	// Undo the multiply. Ids start at 1, so 0 means nothing real.
	id := mulmod(n, inverse, MaxID)
	if id == 0 {
		return 0, errBadCode
	}
	return id, nil
}
