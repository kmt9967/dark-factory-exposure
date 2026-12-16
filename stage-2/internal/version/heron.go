package version

import "strings"

// heronComponents is how many numbers a release has at most. Shorter ones compare as if they
// were followed by zeros, and the key spells those out.
const heronComponents = 5

// heronSuffixes are the kinds of suffix from the oldest to the newest; "" is no suffix.
var heronSuffixes = [...]string{".dev", "a", "b", "rc", "", ".post"}

// heronKey reads [epoch!]release[suffix]. The key is the epoch, five components, the rank of
// the suffix and its number.
func heronKey(key []byte, text string) ([]byte, bool) {
	n, rest, ok := epoch(text, "!")
	if !ok {
		return nil, false
	}
	key = appendNumber(key, n)

	var release [heronComponents]uint32
	for i := 0; ; i++ {
		end := 0
		for end < len(rest) && isDigit(rest[end]) {
			end++
		}
		if i == len(release) {
			return nil, false
		}
		if release[i], ok = number(rest[:end]); !ok {
			return nil, false
		}
		rest = rest[end:]
		if len(rest) < 2 || rest[0] != '.' || !isDigit(rest[1]) {
			break // what is left is a suffix: ".post1" has a letter after its dot
		}
		rest = rest[1:]
	}
	for _, n := range release {
		key = appendNumber(key, n)
	}

	for rank, kind := range heronSuffixes {
		if kind == "" {
			if rest == "" {
				return appendNumber(append(key, byte(rank)), 0), true
			}
			continue
		}
		if after, is := strings.CutPrefix(rest, kind); is {
			n, ok := number(after)
			return appendNumber(append(key, byte(rank)), n), ok
		}
	}
	return nil, false
}
