package core

import (
	"errors"

	"exposure/internal/rules"
)

// The plans of the last days, which a planner can hold against what the scans report since.

// recentDays is for how many days the planner is told of earlier plans.
const recentDays = 14

// recentPlan is what the plan of a day asked for.
type recentPlan struct {
	day   int64
	moves numbers // as in planEvent
	// upgrades are the moves with the indexes of s.planFleet, nil until a plan needs them.
	upgrades []rules.Upgrade
}

// remember keeps the plan of the highest day, and lets go of what no later one will ask for.
func (s *state) remember(day int64, moves numbers) error {
	if len(moves)%2 != 0 {
		return errors.New("a plan with half a move")
	}
	for i := 0; i < len(moves); i += 2 {
		if d := moves[i]; d < 0 || d >= len(s.deployments) {
			return errors.New("a plan for an unknown deployment")
		}
		if _, err := s.releaseNumber(moves[i+1]); err != nil {
			return err
		}
	}
	kept := s.recent[:0]
	for _, p := range s.recent {
		if p.day > day-recentDays {
			kept = append(kept, p)
		}
	}
	clear(s.recent[len(kept):])
	s.recent = append(kept, recentPlan{day: day, moves: moves})
	return nil
}

// recentPlans returns the plans of the last days before a day, oldest first.
func (s *state) recentPlans(day int64) []rules.DayPlan {
	var plans []rules.DayPlan
	for i := range s.recent {
		p := &s.recent[i]
		if p.day < day-recentDays {
			continue
		}
		if p.upgrades == nil {
			p.upgrades = make([]rules.Upgrade, len(p.moves)/2)
			for i := range p.upgrades {
				r := s.released[p.moves[2*i+1]]
				p.upgrades[i] = rules.Upgrade{Deployment: p.moves[2*i], Package: r.pkg.index, Release: r.index}
			}
		}
		plans = append(plans, rules.DayPlan{Day: p.day, Upgrades: p.upgrades})
	}
	return plans
}
