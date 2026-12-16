package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"unicode/utf8"
)

// encoding/json matches field names without regard to case, keeps the last of two equal
// keys and reads 1.0 into an integer. The specification allows none of that, so bodies are
// first read into plain values (map[string]any, []any, string, json.Number, bool, nil) and
// then checked field by field.

// maxDepth is far beyond what any request needs; it bounds the recursion.
const maxDepth = 32

var errMalformed = errors.New("the body is not a single well-formed JSON value")

// parse reads exactly one JSON value with nothing but space around it.
func parse(body []byte) (any, error) {
	// The decoder would silently replace bad UTF-8, making different texts equal.
	if !utf8.Valid(body) {
		return nil, errMalformed
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	v, err := parseValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errMalformed
	}
	return v, nil
}

func parseValue(dec *json.Decoder, depth int) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, errMalformed
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	if depth >= maxDepth {
		return nil, errors.New("the body is nested too deeply")
	}
	var v any
	switch delim {
	case '{':
		object := map[string]any{}
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return nil, errMalformed
			}
			if _, twice := object[name]; twice {
				return nil, fmt.Errorf("the field %q appears twice", clip(name))
			}
			if object[name], err = parseValue(dec, depth+1); err != nil {
				return nil, err
			}
		}
		v = object
	case '[':
		list := []any{}
		for dec.More() {
			item, err := parseValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, item)
		}
		v = list
	default:
		return nil, errMalformed
	}
	if _, err := dec.Token(); err != nil { // the closing delimiter
		return nil, errMalformed
	}
	return v, nil
}

// canonical writes a parsed value with sorted keys and no space, so that equal values give
// equal bytes.
func canonical(b *bytes.Buffer, v any) {
	switch v := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			canonicalString(b, k)
			b.WriteByte(':')
			canonical(b, v[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			canonical(b, item)
		}
		b.WriteByte(']')
	case string:
		canonicalString(b, v)
	case json.Number:
		if v == "-0" {
			v = "0"
		}
		b.WriteString(string(v))
	case bool:
		if v {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	default:
		b.WriteString("null")
	}
}

func canonicalString(b *bytes.Buffer, s string) {
	text, _ := marshal(s) // a string always marshals
	b.Write(text)
}

// clip shortens caller text that is quoted back in a message.
func clip(s string) string {
	const most = 40
	if len(s) <= most {
		return s
	}
	return s[:most] + "..."
}
