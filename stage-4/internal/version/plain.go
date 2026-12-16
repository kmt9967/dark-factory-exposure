package version

import "strings"

// plainKey reads MAJOR.MINOR.PATCH. The key is the three numbers.
func plainKey(key []byte, text string) ([]byte, bool) {
	major, rest, _ := strings.Cut(text, ".")
	minor, patch, _ := strings.Cut(rest, ".")
	for _, part := range [...]string{major, minor, patch} {
		n, ok := number(part) // also refuses a part that is missing, and a fourth one
		if !ok {
			return nil, false
		}
		key = appendNumber(key, n)
	}
	return key, true
}
