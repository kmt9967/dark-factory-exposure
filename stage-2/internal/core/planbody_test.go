package core

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"exposure/internal/planner"
	"exposure/internal/version"
	"exposure/internal/wire"
)

// The plan is rendered in pieces, and must be what wire would have rendered as a whole.
func TestPlanBodyIsWhatWireRenders(t *testing.T) {
	s := &state{}
	for _, id := range []string{"d1", `quoted "\ id`, "<a&b>", "é \x01"} {
		s.deployments = append(s.deployments, &deployment{id: id})
	}
	for i, e := range ecosystems {
		p := &pkg{pkgName: pkgName{e, fmt.Sprintf("<lib & \"%d\">", i)}}
		for _, text := range []string{"1.0", "1.1", "2.0"} {
			if e == version.Plain || e == version.Wren {
				text += ".0"
			}
			v, err := version.Parse(e, text)
			if err != nil {
				t.Fatal(err)
			}
			p.releases = append(p.releases, &release{pkg: p, version: v})
		}
		s.packages = append(s.packages, p)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for _, size := range []int{0, 1, 2, 50} {
		request := wire.Plan{Day: 12, Slots: 1000}
		var upgrades []planner.Upgrade
		var views []wire.UpgradeView
		for range size {
			u := planner.Upgrade{Deployment: random.IntN(len(s.deployments)),
				Package: random.IntN(len(s.packages)), Release: random.IntN(3)}
			p := s.packages[u.Package]
			upgrades = append(upgrades, u)
			views = append(views, wire.UpgradeView{DeploymentID: s.deployments[u.Deployment].id,
				Ecosystem: p.ecosystem, Package: p.name, Version: p.releases[u.Release].version.String()})
		}
		want := wire.JSON(201, wire.PlanBody{Plan: wire.PlanView{Day: 12, Slots: 1000, Upgrades: views}}).Body
		body := s.planBody(request, upgrades)
		if got := body.join(); string(got) != string(want) {
			t.Errorf("%d upgrades:\ngot  %s\nwant %s", size, got, want)
		}
		stored, err := unpack(body.pack())
		if err != nil {
			t.Fatal(err)
		}
		if got := stored.join(); string(got) != string(want) {
			t.Errorf("%d upgrades, stored and read:\ngot  %s\nwant %s", size, got, want)
		}
	}
}

// Damage to the stored form is an error, and never a panic.
func TestDamagedPiecesAreRefused(t *testing.T) {
	p := &pieces{}
	a, b := p.part([]byte("a")), p.part([]byte("bc"))
	p.order = []int{a, b, a}
	whole := p.pack()
	if got, err := unpack(whole); err != nil || string(got.join()) != "abca" {
		t.Fatalf("%v, %v", got, err)
	}
	for at := range whole {
		for _, value := range []byte{0, 1, 3, 127, 128, 255} {
			damaged := slices.Clone(whole)
			damaged[at] = value
			if got, err := unpack(damaged); err == nil {
				got.join()
			}
		}
		if got, err := unpack(whole[:at]); err == nil {
			got.join()
		}
	}
	for _, bad := range [][]byte{nil, {5, 1, 'a'}, {1, 9, 'a'}, {1, 1, 'a', 1}, {0, 0}, {1, 1, 'a', 128}} {
		if _, err := unpack(bad); err == nil {
			t.Errorf("read %v", bad)
		}
	}
}
