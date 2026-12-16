package core

import (
	"bytes"

	"exposure/internal/planner"
	"exposure/internal/wire"
)

// planBody renders the answer to a plan, byte for byte as wire.JSON renders a wire.PlanBody. A
// plan can name 300 deployments and 1,000 releases in 9,000 upgrades, and while it is rendered
// no other change is decided. So each name is rendered once, by wire, and then only repeated.
func (s *state) planBody(b wire.Plan, upgrades []planner.Upgrade) *pieces {
	empty := rendered(wire.PlanBody{Plan: wire.PlanView{Day: b.Day, Slots: b.Slots}})
	body := &pieces{order: make([]int, 0, 2+3*len(upgrades))}
	if len(upgrades) == 0 {
		body.order = append(body.order, body.part(empty))
		return body
	}
	end := []byte("]}}")
	head, tail, comma := body.part(bytes.TrimSuffix(empty, end)), body.part(end), body.part([]byte(","))

	// An upgrade is two parts: `{"deployment_id":"d1"` and the rest, which names the release.
	const noDeployment = `{"deployment_id":""`
	deployments := make([]int, len(s.deployments)) // the number of the part, 0 for none yet
	releases := make([][]int, len(s.packages))
	before := head
	for _, u := range upgrades {
		if deployments[u.Deployment] == 0 {
			id := rendered(s.deployments[u.Deployment].id)
			deployments[u.Deployment] = body.part(append([]byte(`{"deployment_id":`), id...))
		}
		p := s.packages[u.Package]
		if releases[u.Package] == nil {
			releases[u.Package] = make([]int, len(p.releases))
		}
		target := &releases[u.Package][u.Release]
		if *target == 0 {
			*target = body.part(rendered(wire.UpgradeView{
				Ecosystem: p.ecosystem, Package: p.name, Version: p.releases[u.Release].version.String(),
			})[len(noDeployment):])
		}
		body.order = append(body.order, before, deployments[u.Deployment], *target)
		before = comma
	}
	body.order = append(body.order, tail)
	return body
}

func rendered(v any) []byte { return wire.JSON(200, v).Body }
