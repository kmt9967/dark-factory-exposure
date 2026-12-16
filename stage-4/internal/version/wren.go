package version

import "strings"

// What follows the three numbers in the key of a wren version. A pre-release is a list of
// identifiers with a mark before each and one after the last.
const (
	// The end of a list is lower than any identifier: the shorter of two lists is older.
	wrenListEnd      = 0
	wrenAlphanumeric = 1
	wrenNumeric      = 2 // newer than an alphanumeric identifier
	wrenNoPreRelease = 3 // newer than every pre-release

	// After an alphanumeric identifier, lower than any character in one.
	wrenTextEnd = 0
)

// wrenKey reads MAJOR.MINOR.PATCH[-pre-release][+build]. Build metadata is checked but has no
// part in the key.
func wrenKey(key []byte, text string) ([]byte, bool) {
	// A "-" may also stand in the build metadata, so that is cut off first.
	text, build, hasBuild := strings.Cut(text, "+")
	if hasBuild {
		for id := range strings.SplitSeq(build, ".") {
			if !isWrenIdentifier(id) {
				return nil, false
			}
		}
	}
	core, preRelease, hasPreRelease := strings.Cut(text, "-")
	key, ok := plainKey(key, core)
	if !ok {
		return nil, false
	}
	if !hasPreRelease {
		return append(key, wrenNoPreRelease), true
	}
	for id := range strings.SplitSeq(preRelease, ".") {
		switch {
		case !isWrenIdentifier(id):
			return nil, false
		case strings.Trim(id, "0123456789") == "":
			n, ok := number(id)
			if !ok {
				return nil, false
			}
			key = appendNumber(append(key, wrenNumeric), n)
		default:
			key = append(append(append(key, wrenAlphanumeric), id...), wrenTextEnd)
		}
	}
	return append(key, wrenListEnd), true
}

func isWrenIdentifier(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) && !isLetter(s[i]) && s[i] != '-' {
			return false
		}
	}
	return s != ""
}
