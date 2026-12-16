package rules

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// What beyond rules out, brute force must not find: a wrong yes would leave a slot free that
// rule 4 asks to use.
func TestBeyondIsSure(t *testing.T) {
	ruled := 0
	for seed := range uint64(4 * trials) {
		r := rand.New(rand.NewPCG(seed, 13))
		in := random(r)
		// A plan under way, so that there are planned packages and releases taken.
		in.Slots = r.IntN(6)
		start := Starting(in)
		start = start[:r.IntN(len(start)+1)]
		d := NewDraft(in)
		for _, u := range start {
			d.Add([]Upgrade{u})
		}
		if !lawful(in, start) {
			continue // the start of a plan may leave a set half added
		}
		for deployment := range in.Deployments {
			if !in.Deployments[deployment].OpenOn(in.Day) {
				continue
			}
			for _, running := range in.Deployments[deployment].Running {
				pkg := running.Package
				if d.planned[deployment*len(in.Packages)+pkg] != 0 {
					continue
				}
				for release := running.Release + 1; release < len(in.Packages[pkg].Releases); release++ {
					allowed := make([]uint64, d.m.words(pkg))
					put(allowed, release)
					none, dear := d.beyond(deployment, pkg, allowed)
					if !none && !dear {
						continue
					}
					ruled++
					u := Upgrade{deployment, pkg, release}
					found := additions(in, start, deployment, func(v Upgrade) bool { return v == u })
					if none {
						// No set however many slots: ask again with room for all.
						slots := in.Slots
						in.Slots = 99
						found = additions(in, start, deployment, func(v Upgrade) bool { return v == u })
						in.Slots = slots
					}
					if len(found) > 0 {
						t.Fatalf("seed %d: %v ruled out (none %v, dear %v), yet %v fits after %v\n%+v",
							seed, u, none, dear, slices.Clone(found[0]), start, in)
					}
				}
			}
		}
	}
	if ruled < trials/10 {
		t.Fatalf("only %d cases ruled out: the inputs test too little", ruled)
	}
	t.Logf("%d releases ruled out, none wrongly", ruled)
}
