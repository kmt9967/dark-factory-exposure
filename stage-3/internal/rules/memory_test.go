package rules

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// A plan must not depend on what an earlier one left in the memory, or a restart would change
// it. One memory goes through a run of plans, each on the state the one before left behind.
func TestAColdAndAWarmMemoryGiveTheSamePlan(t *testing.T) {
	inputs := []*Input{varied(40, 2, false), varied(40, 2, true)}
	for seed := range uint64(trials) {
		inputs = append(inputs, random(rand.New(rand.NewPCG(seed, 9))))
	}
	for n, in := range inputs {
		warm := NewMemory()
		if n < 2 {
			in.Slots = 100
		}
		for step := range 5 {
			for name, plan := range map[string]func(*Input) []Upgrade{"quick": Quick, "starting": Starting} {
				in.Memory = nil
				cold := plan(in)
				coldSettled, coldFaults := Settle(in, cold)
				in.Memory = warm
				got := plan(in)
				settled, faults := Settle(in, got)
				if !slices.Equal(got, cold) || !slices.Equal(settled, coldSettled) || len(faults) != len(coldFaults) {
					t.Fatalf("input %d, plan %d, %s: cold %v, warm %v", n, step, name, cold, got)
				}
				// And a plan from outside is held to the rules the same way.
				in.Memory = nil
				part := got[:len(got)/2]
				a, _ := Settle(in, part)
				in.Memory = warm
				if b, _ := Settle(in, part); !slices.Equal(a, b) {
					t.Fatalf("input %d, plan %d, %s: settled cold %v, warm %v", n, step, name, a, b)
				}
			}
			in.Memory = warm
			carryOut(in, Quick(in))
		}
	}
}

// carryOut upgrades the deployments and closes what that closes.
func carryOut(in *Input, plan []Upgrade) {
	for _, u := range plan {
		for i := range in.Deployments[u.Deployment].Running {
			running := &in.Deployments[u.Deployment].Running[i]
			if running.Package != u.Package {
				continue
			}
			running.Release = u.Release
			running.Open = slices.DeleteFunc(slices.Clone(running.Open), func(o Open) bool {
				return !in.Packages[u.Package].Advisories[o.Advisory].Inside[u.Release]
			})
		}
	}
}

func TestAChangedPackageEmptiesTheMemory(t *testing.T) {
	in := varied(10, 1, false)
	in.Memory = NewMemory()
	if len(Quick(in)) == 0 {
		t.Fatal("no plan")
	}
	// Every release that could be moved to is yanked: nothing may be remembered from before.
	for p := range in.Packages {
		in.Packages[p].Revision++
		for r := 9; r < len(in.Packages[p].Releases); r++ {
			in.Packages[p].Releases[r].Yanked = true
		}
	}
	if plan := Quick(in); len(plan) != 0 {
		t.Fatalf("%v", plan)
	}
}

// A kept plan is for one state: whatever it follows from makes another one.
func TestAKeptPlanIsOnlyForItsOwnState(t *testing.T) {
	changes := map[string]func(*Input, *rand.Rand){
		"the day":  func(in *Input, r *rand.Rand) { in.Day += int64(1 + r.IntN(30)) },
		"slots":    func(in *Input, r *rand.Rand) { in.Slots = r.IntN(8) },
		"weight":   func(in *Input, r *rand.Rand) { in.Deployments[r.IntN(len(in.Deployments))].Criticality = 1 + r.IntN(9) },
		"a freeze": func(in *Input, r *rand.Rand) { in.Deployments[r.IntN(len(in.Deployments))].Frozen = []Span{{0, 1000}} },
		"a release run": func(in *Input, r *rand.Rand) {
			d := &in.Deployments[r.IntN(len(in.Deployments))]
			if len(d.Running) > 0 {
				d.Running = slices.Clone(d.Running)
				running := &d.Running[r.IntN(len(d.Running))]
				running.Release = r.IntN(len(in.Packages[running.Package].Releases))
			}
		},
	}
	for seed := range uint64(trials) {
		for name, change := range changes {
			r := rand.New(rand.NewPCG(seed, 11))
			in := random(r)
			in.Memory = NewMemory()
			Quick(in)
			change(in, r)
			warm := Quick(in)
			settled, faults := Settle(in, warm)
			in.Memory = nil
			cold := Quick(in)
			if !slices.Equal(warm, cold) || !slices.Equal(settled, cold) || len(faults) > 0 {
				t.Fatalf("seed %d, %s: cold %v, warm %v, %v", seed, name, cold, warm, faults)
			}
		}
	}
}
