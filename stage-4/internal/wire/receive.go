package wire

import (
	"bytes"
	"crypto/sha256"
	"unicode/utf8"
)

const maxKeyLength = 200

// Received is what the server took off the socket for one of the POSTs that change state.
type Received struct {
	Op     Op
	Token  string   // bearer token, "" when there is none
	Path   string   // the path with ids decoded, such as /advisories/A1/exploited
	PathID string   // the id in the path, "" when none
	Keys   []string // every Idempotency-Key header
	Body   []byte
}

// NewRequest validates the key and the body and fingerprints the body. It never refuses:
// what is wrong is put in Problem for the core to report after its earlier checks.
func NewRequest(in Received) Request {
	req := Request{Op: in.Op, Token: in.Token, PathID: in.PathID}

	value, parseErr := parse(in.Body)
	req.Fingerprint = fingerprint(in.Path, in.Body, value, parseErr == nil)

	err := parseErr
	if err == nil {
		req.Body, err = decodeValue(in.Op, value)
	}
	if err != nil {
		req.Problem = err.Error()
	}

	if key, ok := validKey(in.Keys); ok {
		req.Key = key
	} else {
		req.Body = nil
		if req.Problem == "" {
			req.Problem = "the header Idempotency-Key must be given once, with 1 to 200 characters"
		}
	}
	return req
}

func validKey(keys []string) (string, bool) {
	if len(keys) != 1 {
		return "", false
	}
	// A key that is not UTF-8 would not read back the same from the journal.
	n := utf8.RuneCountInString(keys[0])
	return keys[0], utf8.ValidString(keys[0]) && n >= 1 && n <= maxKeyLength
}

// fingerprint identifies "the same body on the same path": equal JSON values agree whatever
// their spacing and key order, and list order counts.
func fingerprint(path string, raw []byte, value any, isJSON bool) [32]byte {
	var b bytes.Buffer
	b.WriteString(path)
	b.WriteByte(0)
	if isJSON {
		b.WriteByte('j')
		canonical(&b, value)
	} else {
		b.WriteByte('r')
		b.Write(raw)
	}
	return sha256.Sum256(b.Bytes())
}
