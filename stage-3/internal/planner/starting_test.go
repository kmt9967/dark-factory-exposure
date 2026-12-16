package planner

import (
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// walk is the starting policy word for word: every open exposure by weight, then deployment, then
// advisory; each closed, unless its pair has an upgrade, by the oldest release that fits.
func walk(in *Input) []Upgrade {
	type exposure struct {
		deployment int
		running    Running
		advisory   Advisory
		weight     int64
	}
	var all []exposure
	for d, deployment := range in.Deployments {
		for _, r := range deployment.Running {
			for _, o := range r.Open {
				a := in.Packages[r.Package].Advisories[o.Advisory]
				all = append(all, exposure{d, r, a, weight(deployment.Criticality, &a, o.FixBy, in.Day)})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.weight != b.weight {
			return a.weight > b.weight
		}
		if a.deployment != b.deployment {
			return a.deployment < b.deployment
		}
		return a.advisory.ID < b.advisory.ID
	})
	plan, slots, planned := []Upgrade{}, countSlots(in.Packages), map[[2]int]bool{}
	for _, e := range all {
		p := e.running.Package
		if planned[[2]int{e.deployment, p}] || !openOn(&in.Deployments[e.deployment], in.Day) {
			continue
		}
		for t := e.running.Release + 1; t < len(in.Packages[p].Releases); t++ {
			if !e.advisory.Inside[t] && !in.Packages[p].Releases[t].Yanked &&
				slots.used+slots.cost(p, t) <= in.Slots {
				slots.add(p, t)
				planned[[2]int{e.deployment, p}] = true
				plan = append(plan, Upgrade{Deployment: e.deployment, Package: p, Release: t})
				break
			}
		}
	}
	return plan
}

func TestStartingPlanIsTheWalkOfTheSpecification(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	joined := 0
	for i := 0; i < 5000; i++ {
		in := randomInput(rng)
		got, want := startingPlan(in, newestOutside(in.Packages)), walk(in)
		if !reflect.DeepEqual(sorted(got), sorted(want)) {
			t.Fatalf("input %d: plan %v, want %v", i, got, want)
		}
		if len(got) > in.Slots {
			joined++
		}
	}
	if joined == 0 {
		t.Error("no plan had more upgrades than slots: joining was not tried")
	}
}

func sorted(plan []Upgrade) []Upgrade {
	sort.Slice(plan, func(i, j int) bool {
		a, b := plan[i], plan[j]
		return a.Deployment < b.Deployment || a.Deployment == b.Deployment && a.Package < b.Package
	})
	return plan
}
