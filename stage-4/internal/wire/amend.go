package wire

import (
	"fmt"

	"exposure/internal/version"
)

// The most ranges an advisory has.
const maxRanges = 10

// decodeAmendment judges all of an amendment that needs no ecosystem.
func decodeAmendment(r *reader, v any) Amendment {
	o := r.object(v, "the body", "day", "ranges", "severity")
	a := Amendment{Day: r.day(o)}
	_, hasRanges := o["ranges"]
	_, hasSeverity := o["severity"]
	if hasRanges {
		for _, entry := range r.list(o, "ranges", 1, maxRanges) {
			bounds := r.object(entry, "a range", "introduced", "fixed")
			a.Ranges = append(a.Ranges, RangeText{r.boundText(bounds, "introduced"), r.boundText(bounds, "fixed")})
		}
	}
	if hasSeverity {
		severity := int(r.integer(o, "severity", 0, 100))
		a.Severity = &severity
	}
	if !hasRanges && !hasSeverity {
		r.fail("an amendment needs ranges, severity or both")
	}
	return a
}

// boundText is one end of a range as written: a string, or nil for null. It must be present
// either way.
func (r *reader) boundText(o map[string]any, name string) *string {
	if v, ok := o[name]; ok && v == nil {
		return nil
	}
	s := r.text(o, name)
	return &s
}

// ParseRanges reads the ranges of an amendment as ranges of the ecosystem e, by the rules that
// hold for the ranges of a new advisory. It returns nil for nil.
func ParseRanges(e version.Ecosystem, texts []RangeText) ([]version.Range, error) {
	if texts == nil {
		return nil, nil
	}
	out := make([]version.Range, len(texts))
	for i, text := range texts {
		from, err := parseBound(e, "introduced", text.Introduced)
		if err != nil {
			return nil, err
		}
		to, err := parseBound(e, "fixed", text.Fixed)
		if err != nil {
			return nil, err
		}
		if from != nil && to != nil && from.Compare(*to) >= 0 {
			return nil, fmt.Errorf("introduced must be older than fixed")
		}
		out[i] = version.Range{Introduced: from, Fixed: to}
	}
	return out, nil
}

func parseBound(e version.Ecosystem, name string, text *string) (*version.V, error) {
	if text == nil {
		return nil, nil
	}
	v, err := version.Parse(e, *text)
	if err != nil {
		return nil, fmt.Errorf("%s must be a version of the %s ecosystem, at most 64 characters", name, e)
	}
	return &v, nil
}
