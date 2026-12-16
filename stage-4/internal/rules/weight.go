package rules

// Factors of an exposure's weight (specification §11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

// Weight is the weight of an open exposure on day (specification §11).
func Weight(criticality int, a *Advisory, fixBy, day int64) int64 {
	w := int64(criticality) * int64(a.Severity)
	if a.Exploited >= 0 && a.Exploited <= day {
		w *= exploitedFactor
	}
	if day > fixBy {
		w *= overdueFactor
	}
	return w
}

// AcceptedOn says whether the exposure is accepted on day: a plan of that day need not close
// it, and nothing asks it to.
func (o *Open) AcceptedOn(day int64) bool { return day <= o.AcceptedUntil }

// OpenOn says whether the deployment may be upgraded on day: in one of its windows and not
// frozen.
func (d *Deployment) OpenOn(day int64) bool {
	if !d.Windows[day%7] {
		return false
	}
	for _, f := range d.Frozen {
		if f.From <= day && day <= f.Until {
			return false
		}
	}
	return true
}
