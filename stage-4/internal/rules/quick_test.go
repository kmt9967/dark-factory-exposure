package rules

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// varied is a fleet in which no two deployments run the same: thirty packages whose 1.0.0
// requires the next ten, every deployment behind on all but one of them, each at its own old
// release. broken makes the eleventh of them impossible to move, so that many exposures have no
// set.
func varied(deployments, advisories int, broken bool) *Input {
	const packages, old = 30, 9
	in := &Input{Day: 10, Slots: 1000}
	for p := range packages {
		pkg := Package{Name: fmt.Sprintf("p%02d", p), Shared: true}
		for r := range old + 3 {
			release := Release{}
			for k := 1; k <= 10 && r >= old; k++ {
				q := Requirement{Package: (p + k) % packages, From: old, To: old + 1}
				if r > old {
					q.From, q.To = old+1, old+3
				}
				if broken && q.Package == 10 {
					q.From, q.To = old+3, old+3
				}
				release.Requires = append(release.Requires, q)
			}
			pkg.Releases = append(pkg.Releases, release)
		}
		for a := range advisories {
			inside := make([]bool, old+3)
			for r := range old {
				inside[r] = true
			}
			pkg.Advisories = append(pkg.Advisories, Advisory{ID: fmt.Sprintf("A%02d-%02d", p, a),
				Severity: 1 + a%4, Inside: inside})
		}
		in.Packages = append(in.Packages, pkg)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for i := range deployments {
		dep := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 1 + i%5, Windows: [7]bool{true, true, true, true, true, true, true}}
		current := random.IntN(packages)
		for p := range packages {
			running := Running{Package: p, Release: random.IntN(old)}
			if p == current {
				running.Release = old
			} else {
				for a := range advisories {
					running.Open = append(running.Open, Open{Advisory: a, FixBy: 20})
				}
			}
			dep.Running = append(dep.Running, running)
		}
		in.Deployments = append(in.Deployments, dep)
	}
	return in
}

// Many easy searches must not add up to a bound: every package of every deployment can move, so
// each plan has to take them all, however it is made.
func TestNoDeploymentPaysForAnother(t *testing.T) {
	const deployments = 270
	in := varied(deployments, 2, false)
	for name, plan := range map[string]func(*Input) []Upgrade{"starting": Starting, "quick": Quick} {
		start := time.Now()
		upgrades := plan(in)
		took := time.Since(start)
		// All but the one that already runs 1.0.0.
		if len(upgrades) != deployments*29 {
			t.Errorf("%s: %d upgrades, want %d", name, len(upgrades), deployments*29)
		}
		start = time.Now()
		if _, faults := Settle(in, upgrades); len(faults) > 0 {
			t.Errorf("%s: %d faults, first %s", name, len(faults), faults[0])
		}
		t.Logf("%s: %v, Settle %v", name, took, time.Since(start))
	}
}

func TestPlansWhereManyExposuresHaveNoSet(t *testing.T) {
	in := varied(300, 2, true)
	for name, plan := range map[string]func(*Input) []Upgrade{"starting": Starting, "quick": Quick} {
		start := time.Now()
		upgrades := plan(in)
		took := time.Since(start)
		start = time.Now()
		got, faults := Settle(in, upgrades)
		if len(faults) > 0 || !slices.Equal(got, upgrades) {
			t.Errorf("%s: %d faults, first %s", name, len(faults), faults[0])
		}
		t.Logf("%s: %d upgrades in %v, Settle %v", name, len(upgrades), took, time.Since(start))
	}
}

// Quick is held to rules 3 and 4 by the same brute force as Settle, on random inputs.
func TestQuickIsLawful(t *testing.T) {
	for seed := range uint64(trials) {
		r := rand.New(rand.NewPCG(seed, 5))
		in := random(r)
		if r.IntN(3) == 0 {
			in.Slots = 30
		}
		plan := Quick(in)
		if !lawful(in, plan) {
			t.Fatalf("seed %d: unlawful %v\n%+v", seed, plan, in)
		}
		if slotsOf(in, plan) < in.Slots {
			for _, e := range exposures(in, plan) {
				if s := additions(in, plan, e.d, func(u Upgrade) bool { return closes(in, e, u) }); len(s) > 0 {
					t.Fatalf("seed %d: rule 4: %v could join %v\n%+v", seed, s[0], plan, in)
				}
			}
		}
	}
}
