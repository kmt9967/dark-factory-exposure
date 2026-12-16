package version

import "strings"

// How the characters of a non-digit run stand in the key of a crane version. Letters stand for
// themselves, between these.
const (
	craneTilde  = 1
	craneRunEnd = 2
	craneDot    = 'z' + 1
	cranePlus   = 'z' + 2
)

// craneKey reads [epoch:]upstream[-revision]. The key is the epoch and the two parts.
func craneKey(key []byte, text string) ([]byte, bool) {
	n, rest, ok := epoch(text, ":")
	if !ok {
		return nil, false
	}
	upstream, revision, hasRevision := strings.Cut(rest, "-")
	if !hasRevision {
		revision = "0"
	}
	if upstream == "" || !isDigit(upstream[0]) {
		return nil, false
	}
	key, ok = appendCranePart(appendNumber(key, n), upstream)
	if !ok {
		return nil, false
	}
	return appendCranePart(key, revision)
}

// appendCranePart adds a part to the key: each run of characters that are not digits, its end,
// and the number after it.
//
// A part that has ended compares as if empty runs followed. One more end of a run says that: no
// other part has an end there, because a non-digit run after the first is never empty.
func appendCranePart(key []byte, part string) ([]byte, bool) {
	if part == "" {
		return nil, false
	}
	for part != "" {
		i := 0
		for ; i < len(part) && !isDigit(part[i]); i++ {
			switch c := part[i]; {
			case isLetter(c):
				key = append(key, c)
			case c == '~':
				key = append(key, craneTilde)
			case c == '.':
				key = append(key, craneDot)
			case c == '+':
				key = append(key, cranePlus)
			default:
				return nil, false
			}
		}
		key, part = append(key, craneRunEnd), part[i:]

		n := uint32(0) // what an empty run of digits counts as
		if part != "" {
			for i = 0; i < len(part) && isDigit(part[i]); i++ {
			}
			var ok bool
			if n, ok = digits(part[:i]); !ok {
				return nil, false
			}
			part = part[i:]
		}
		key = appendNumber(key, n)
	}
	return append(key, craneRunEnd), true
}
