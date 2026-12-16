// Package version holds the version numbers of released software: their one text form,
// their order, and the ranges an advisory covers.
package version

import (
	"errors"
	"strconv"
	"strings"
)

// maxDigits bounds each component, so a component always fits a uint32.
const maxDigits = 9

// ErrSyntax reports a text that is not MAJOR.MINOR.PATCH.
var ErrSyntax = errors.New("not a version of the form MAJOR.MINOR.PATCH")

// V is a version. Versions are comparable with ==, and V can be a map key.
type V struct{ Major, Minor, Patch uint32 }

// Parse reads the only accepted text form: three numbers of 1 to 9 digits without leading
// zeros, joined by dots, and nothing else.
func Parse(s string) (V, error) {
	major, rest, ok := strings.Cut(s, ".")
	if !ok {
		return V{}, ErrSyntax
	}
	minor, patch, ok := strings.Cut(rest, ".")
	if !ok {
		return V{}, ErrSyntax
	}
	a, okA := number(major)
	b, okB := number(minor)
	c, okC := number(patch)
	if !okA || !okB || !okC {
		return V{}, ErrSyntax
	}
	return V{a, b, c}, nil
}

// number reads one component. strconv is too lenient here: it accepts signs and zeros in front.
func number(s string) (uint32, bool) {
	if len(s) == 0 || len(s) > maxDigits || (s[0] == '0' && len(s) > 1) {
		return 0, false
	}
	var n uint32
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + uint32(s[i]-'0')
	}
	return n, true
}

// Compare is negative when v is older than w, zero when they are equal, positive when newer.
func (v V) Compare(w V) int {
	switch {
	case v.Major != w.Major:
		return order(v.Major, w.Major)
	case v.Minor != w.Minor:
		return order(v.Minor, w.Minor)
	default:
		return order(v.Patch, w.Patch)
	}
}

func order(a, b uint32) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// String gives the text form that Parse reads.
func (v V) String() string {
	b := make([]byte, 0, 3*maxDigits+2)
	b = strconv.AppendUint(b, uint64(v.Major), 10)
	b = append(b, '.')
	b = strconv.AppendUint(b, uint64(v.Minor), 10)
	b = append(b, '.')
	b = strconv.AppendUint(b, uint64(v.Patch), 10)
	return string(b)
}

// Range is the versions from Introduced (included) to Fixed (excluded). A nil bound is open.
type Range struct{ Introduced, Fixed *V }

// Contains tells whether v lies inside the range.
func (r Range) Contains(v V) bool {
	return (r.Introduced == nil || v.Compare(*r.Introduced) >= 0) &&
		(r.Fixed == nil || v.Compare(*r.Fixed) < 0)
}
