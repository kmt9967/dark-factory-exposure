package planner

import "exposure/internal/rules"

// The sets of sets.go are small. Where a fix moves more packages together than they hold, the
// market does not see it, and what it buys instead can stand in the way: a plan upgrades a
// package only once. rules.Quick looks for sets of any size, though not for the best ones. So the
// market's plan has to be worth as much as Quick's by the values of the pairs, or Quick's is
// taken.

// best returns the plan of the market, or that of rules.Quick when it avoids more loss.
func best(in *Input, o *outlook, packages []judged, plan []Upgrade) []Upgrade {
	s := newScale(in, o, packages)
	enough := s.worth(rules.Quick(in))
	if s.worth(plan) >= enough {
		return plan
	}
	// Before it is turned down, the plan gets what rule 4 adds to it in any case.
	if settled, _ := rules.Settle(in, plan); s.worth(settled) >= enough {
		return settled
	}
	return rules.Quick(in) // again, because Settle has used up its proof of the first
}

// scale weighs whole plans.
type scale struct {
	in       *Input
	o        *outlook
	packages []judged
	pairs    []*pair // by package and deployment, nil when it cannot be upgraded today
}

func newScale(in *Input, o *outlook, packages []judged) *scale {
	s := &scale{in, o, packages, make([]*pair, len(packages)*len(in.Deployments))}
	for p := range packages {
		for i := range packages[p].pairs {
			q := &packages[p].pairs[i]
			s.pairs[p*len(in.Deployments)+q.deployment] = q
		}
	}
	return s
}

func (s *scale) pair(deployment, pkg int) *pair {
	return s.pairs[pkg*len(s.in.Deployments)+deployment]
}

// worth is the loss that the plan avoids.
func (s *scale) worth(plan []Upgrade) float64 {
	sum := 0.0
	for _, u := range plan {
		if q := s.pair(u.Deployment, u.Package); q != nil {
			sum += s.upgrade(q, u)
		}
	}
	return sum
}

// upgrade is the value of one upgrade. A release older than the targets has none of its own; it
// counts for the part of the newest release's that its share of the open exposures makes up.
func (s *scale) upgrade(q *pair, u Upgrade) float64 {
	f := s.packages[u.Package].future
	for t, target := range f.targets {
		if target == u.Release {
			return q.value[t]
		}
	}
	closed, all := 0.0, 0.0
	for _, open := range q.running.Open {
		if open.AcceptedOn(s.in.Day) {
			continue
		}
		g := f.known[open.Advisory]
		cost := g.steady + g.rising*s.o.soon[0]
		if s.in.Day > open.FixBy {
			cost *= overdueFactor
		}
		all += cost
		if !s.in.Packages[u.Package].Advisories[open.Advisory].Inside[u.Release] {
			closed += cost
		}
	}
	if all == 0 {
		return 0
	}
	return max(0, q.value[len(f.targets)-1]) * closed / all
}
