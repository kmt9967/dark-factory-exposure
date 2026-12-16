// Package version holds the versions of released software: what each ecosystem accepts as one,
// their order, and the ranges an advisory covers.
//
// Every ecosystem has a file of its own, which turns a text into a key. Keys compare byte by
// byte in the ecosystem's order, so the order is worked out once, when a version is read, and
// versions that are written differently but are the same have the same key.
package version

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// MaxLength is the greatest number of characters in a version, in every ecosystem.
const MaxLength = 64

// V is a version of some ecosystem, as it was written. Comparing two of them with == compares
// the texts too: use Compare or Key to tell whether they are the same version.
type V struct{ text, key string }

// errSyntax is what the ecosystems answer to a text that is not a version of theirs.
var errSyntax = errors.New("not a version")

// Parse reads a version of the ecosystem. It accepts exactly the texts the specification
// describes.
func Parse(e Ecosystem, text string) (V, error) {
	if len(text) > MaxLength {
		return V{}, fmt.Errorf("a version has at most %d characters", MaxLength)
	}
	// Keys are mostly short, so this room spares the allocations of growing one.
	key, ok := make([]byte, 0, 32), false
	switch e {
	case Plain:
		key, ok = plainKey(key, text)
	case Wren:
		key, ok = wrenKey(key, text)
	case Heron:
		key, ok = heronKey(key, text)
	case Crane:
		key, ok = craneKey(key, text)
	}
	if !ok {
		return V{}, fmt.Errorf("%w of the ecosystem %s", errSyntax, e)
	}
	return V{text: text, key: string(key)}, nil
}

// Compare is negative when v is older than w, positive when it is newer, and zero when they are
// the same version. Both must be of one ecosystem.
func (v V) Compare(w V) int { return strings.Compare(v.key, w.key) }

// Key is equal for two versions of one ecosystem exactly when they are the same version. It is
// not text.
func (v V) Key() string { return v.key }

// String is the version as it was written.
func (v V) String() string { return v.text }

// Range is the versions from Introduced (included) to Fixed (excluded). A nil bound is open.
type Range struct{ Introduced, Fixed *V }

// Contains tells whether v lies inside the range.
func (r Range) Contains(v V) bool {
	return (r.Introduced == nil || v.Compare(*r.Introduced) >= 0) &&
		(r.Fixed == nil || v.Compare(*r.Fixed) < 0)
}

// The pieces that several ecosystems share.

// maxDigits bounds every run of digits that is compared as a number, so each fits a uint32.
const maxDigits = 9

// appendNumber adds a number to a key: four bytes, the highest first, compare as the number
// does.
func appendNumber(key []byte, n uint32) []byte { return binary.BigEndian.AppendUint32(key, n) }

// number reads a decimal number without a sign or leading zeros. strconv accepts both.
func number(s string) (uint32, bool) {
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	return digits(s)
}

// digits reads a run of 1 to 9 digits, which may have leading zeros.
func digits(s string) (uint32, bool) {
	if len(s) == 0 || len(s) > maxDigits {
		return 0, false
	}
	var n uint32
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return 0, false
		}
		n = n*10 + uint32(s[i]-'0')
	}
	return n, true
}

// epoch splits a text at the separator after its epoch. Without one the epoch is 0.
func epoch(text, separator string) (n uint32, rest string, ok bool) {
	before, after, found := strings.Cut(text, separator)
	if !found {
		return 0, text, true
	}
	n, ok = number(before)
	return n, after, ok
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isLetter(c byte) bool { return 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' }
