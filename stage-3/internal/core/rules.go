package core

// The rules of the specification that are arithmetic on plain values.

// Factors of an exposure's weight (§11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

// fixBy is the day by which an exposure opened on openedDay must be fixed (§9).
func fixBy(openedDay int64, severity int) int64 {
	switch {
	case severity >= 90:
		return openedDay + 7
	case severity >= 70:
		return openedDay + 30
	case severity >= 40:
		return openedDay + 90
	default:
		return openedDay + 180
	}
}

// isOverdue tells whether an exposure is overdue on day (§9). The fix-by day itself is in time.
func isOverdue(fixBy, day int64) bool { return day > fixBy }

// weight is what an open exposure costs per day (§11).
func weight(criticality, severity int, exploited, overdue bool) int64 {
	w := int64(criticality) * int64(severity)
	if exploited {
		w *= exploitedFactor
	}
	if overdue {
		w *= overdueFactor
	}
	return w
}

// weekday is the number a window has for a day (§3).
func weekday(day int64) int { return int(day % 7) }

// span is a range of days, both ends included.
type span struct{ from, until int64 }

// includes tells whether the day lies in the span.
func (s span) includes(day int64) bool { return s.from <= day && day <= s.until }
