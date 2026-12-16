package planner

import (
	"slices"

	"exposure/internal/rules"
)

// The sets of sets.go are small. Where a fix moves more packages together than they hold, the
// market does not see it, and what it buys instead can stand in the way: a plan upgrades a
// package only once. rules.Quick looks for sets of any size, though not for the best ones. So the
// market's plan has to be worth as much as Quick's by the values of the pairs, or Quick's is
// taken.

// best returns the plan of the market, or that of rules.Quick when it avoids more loss.
func best(in *Input, o *outlook, packages []judged, plan []Upgrade) []Upgrade {
	s := newScale(in, o, packages)
	quick := s.join(rules.Quick(in))
	enough := s.worth(quick)
	if s.worth(plan) >= enough {
		return plan
	}
	// Before it is turned down, the plan gets what rule 4 adds to it in any case.
	if settled, _ := rules.Settle(in, plan); s.worth(settled) >= enough {
		return settled
	}
	return s.join(rules.Quick(in)) // again, because Settle has used up its proof of the first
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

// join lets every deployment move to the releases of shared packages that the plan has a slot
// for, as far as rule 3 allows and where it gains. Quick stops when the slots are used up, but
// this takes none.
func (s *scale) join(plan []Upgrade) []Upgrade {
	taken := make([]int, len(s.in.Packages)) // the newest release of the package on the plan, plus 1
	planned := map[[2]int]int{}              // deployment and package: the release
	for _, u := range plan {
		planned[[2]int{u.Deployment, u.Package}] = u.Release
		if s.in.Packages[u.Package].Shared {
			taken[u.Package] = max(taken[u.Package], u.Release+1)
		}
	}
	joined := slices.Clip(plan)
	at := make([]int, len(s.in.Packages)) // by package: the release the deployment would run, plus 1
	moves := make([]bool, len(s.in.Packages))
	for d := range s.in.Deployments {
		running := s.in.Deployments[d].Running
		some := false
		for i := range running {
			p, release := running[i].Package, running[i].Release
			if r, ok := planned[[2]int{d, p}]; ok {
				release = r
			} else if s.pair(d, p) != nil && taken[p] > release+1 {
				release, moves[p], some = taken[p]-1, true, true
			}
			at[p] = release + 1
		}
		if some {
			s.settleMoves(running, at, moves)
			set := []Upgrade{}
			for i := range running {
				if p := running[i].Package; moves[p] {
					set = append(set, Upgrade{Deployment: d, Package: p, Release: at[p] - 1})
				}
			}
			if s.worth(set) > 0 {
				joined = append(joined, set...)
			}
		}
		for i := range running {
			at[running[i].Package], moves[running[i].Package] = 0, false
		}
	}
	return joined
}

// settleMoves takes moves back until every requirement of or on a package that still moves holds.
func (s *scale) settleMoves(running []Running, at []int, moves []bool) {
	stay := func(r *Running) {
		at[r.Package], moves[r.Package] = r.Release+1, false
	}
	for again := true; again; {
		again = false
		for i := range running {
			holder := &running[i]
			for _, q := range s.in.Packages[holder.Package].Releases[at[holder.Package]-1].Requires {
				if q.Package >= 0 && at[q.Package] > q.From && at[q.Package] <= q.To {
					continue
				}
				if moves[holder.Package] {
					stay(holder)
					again = true
					break
				}
				if q.Package >= 0 && moves[q.Package] {
					for j := range running {
						if running[j].Package == q.Package {
							stay(&running[j])
						}
					}
					again = true
				}
			}
		}
	}
}
