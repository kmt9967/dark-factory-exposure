package wire

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"exposure/internal/version"
)

// MaxDay is the largest day accepted. It is well above any real day and leaves room below
// the int64 limit for every day derived from one, such as a fix-by day.
const MaxDay int64 = 9_000_000_000_000_000_000

// reader checks parsed values field by field and keeps the first problem. After a problem
// its methods return zero values, so a decoder reads straight through and asks once.
type reader struct{ err error }

func (r *reader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format, args...)
	}
}

// object is v as an object that has no field besides names. Presence is checked by the
// field's own getter.
func (r *reader) object(v any, where string, names ...string) map[string]any {
	o, ok := v.(map[string]any)
	if !ok {
		r.fail("%s must be a JSON object", where)
		return nil
	}
	unknown := ""
	for name := range o {
		// The smallest one, so that the message does not depend on map order.
		if !slices.Contains(names, name) && (unknown == "" || name < unknown) {
			unknown = name
		}
	}
	if unknown != "" {
		r.fail("%s has a field %q that is not known", where, clip(unknown))
	}
	return o
}

func (r *reader) field(o map[string]any, name string) any {
	v, ok := o[name]
	if !ok {
		r.fail("the field %q is missing", name)
	}
	return v
}

// integer is a JSON integer in [min, max]: not 1.0, not 1e2, not "1".
func (r *reader) integer(o map[string]any, name string, min, max int64) int64 {
	return r.integerValue(r.field(o, name), name, min, max)
}

func (r *reader) integerValue(v any, name string, min, max int64) int64 {
	number, ok := v.(json.Number)
	if ok && !strings.ContainsAny(string(number), ".eE") {
		n, err := strconv.ParseInt(string(number), 10, 64)
		if err == nil && n >= min && n <= max {
			return n
		}
	}
	r.fail("%s must be an integer from %d to %d", name, min, max)
	return 0
}

func (r *reader) day(o map[string]any) int64 { return r.integer(o, "day", 0, MaxDay) }

func (r *reader) text(o map[string]any, name string) string {
	s, ok := r.field(o, name).(string)
	if !ok {
		r.fail("%s must be a string", name)
	}
	return s
}

// secret is a token: any non-empty string.
func (r *reader) secret(o map[string]any, name string) string {
	s := r.text(o, name)
	if s == "" {
		r.fail("%s must be a non-empty string", name)
	}
	return s
}

func (r *reader) id(o map[string]any, name string) string {
	s := r.text(o, name)
	if !ValidID(s) {
		r.fail("%s must be 1 to 64 characters of A-Z a-z 0-9 _ . : -", name)
	}
	return s
}

func (r *reader) packageName(o map[string]any) string {
	s := r.text(o, "package")
	if !validName(s) {
		r.fail("package must be 1 to 64 characters of a-z 0-9 -, not starting with -")
	}
	return s
}

// ecosystem is the optional field of that name; a body without it means plain.
func (r *reader) ecosystem(o map[string]any) version.Ecosystem {
	if _, given := o["ecosystem"]; !given {
		return version.Plain
	}
	e, ok := version.ParseEcosystem(r.text(o, "ecosystem"))
	if !ok {
		r.fail(`ecosystem must be "plain", "wren", "heron" or "crane"`)
		return version.Plain
	}
	return e
}

func (r *reader) version(o map[string]any, name string, e version.Ecosystem) version.V {
	s := r.text(o, name)
	v, err := version.Parse(e, s)
	if err != nil {
		r.fail("%s must be a version of the %s ecosystem, at most 64 characters", name, e)
	}
	return v
}

// bound is one end of a range: a version, or null. It must be present either way.
func (r *reader) bound(o map[string]any, name string, e version.Ecosystem) *version.V {
	if v, ok := o[name]; ok && v == nil {
		return nil
	}
	v := r.version(o, name, e)
	return &v
}

// list is an array of at least min and at most max entries.
func (r *reader) list(o map[string]any, name string, min, max int) []any {
	l, ok := r.field(o, name).([]any)
	switch {
	case !ok:
		r.fail("%s must be an array", name)
	case len(l) < min:
		r.fail("%s must have at least %d entry", name, min)
	case max >= 0 && len(l) > max:
		r.fail("%s must have at most %d entries", name, max)
	default:
		return l
	}
	return nil
}

func (r *reader) criticality(o map[string]any) int {
	return int(r.integer(o, "criticality", 1, 5))
}

// windows is a non-empty list of distinct weekdays 0 to 6, kept in the order given.
func (r *reader) windows(o map[string]any) []int {
	entries := r.list(o, "windows", 1, 7)
	days := make([]int, 0, len(entries))
	for _, entry := range entries {
		d := int(r.integerValue(entry, "a window", 0, 6))
		if slices.Contains(days, d) {
			r.fail("windows must not repeat a day")
		}
		days = append(days, d)
	}
	return days
}

// ValidID tells whether s can be a team, deployment or advisory id.
func ValidID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '_' || c == '.' || c == ':' || c == '-') {
			return false
		}
	}
	return true
}

func validName(s string) bool {
	if len(s) == 0 || len(s) > 64 || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}
