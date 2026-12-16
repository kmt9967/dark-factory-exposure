package core

import (
	"bytes"

	"exposure/internal/planner"
	"exposure/internal/wire"
)

// planBody renders the answer to a plan, byte for byte as wire.JSON renders a wire.PlanBody. A
// plan can name 300 deployments and 1,000 releases in 9,000 upgrades, and while it is rendered
// no other change is decided. So each name is rendered once, by wire, and then copied.
func (s *state) planBody(b wire.Plan, upgrades []planner.Upgrade) []byte {
	empty := rendered(wire.PlanBody{Plan: wire.PlanView{Day: b.Day, Slots: b.Slots}})
	if len(upgrades) == 0 {
		return empty
	}
	tail := []byte("]}}")
	head := bytes.TrimSuffix(empty, tail)

	names := s.renderNames(upgrades)
	size := len(empty)
	for _, u := range upgrades {
		size += len(names.deployments[u.Deployment]) + len(names.releases[u.Package][u.Release]) + 1
	}
	body := append(make([]byte, 0, size), head...)
	for i, u := range upgrades {
		if i > 0 {
			body = append(body, ',')
		}
		body = append(body, names.deployments[u.Deployment]...)
		body = append(body, names.releases[u.Package][u.Release]...)
	}
	return append(body, tail...)
}

// upgradeNames holds the two halves of the rendered upgrades of a plan.
type upgradeNames struct {
	deployments [][]byte   // `{"deployment_id":"d1"`
	releases    [][][]byte // by package and release: `,"ecosystem":"wren","package":"libz","version":"1.0"}`
}

func (s *state) renderNames(upgrades []planner.Upgrade) upgradeNames {
	names := upgradeNames{make([][]byte, len(s.deployments)), make([][][]byte, len(s.packages))}
	const noDeployment = `{"deployment_id":""`
	for _, u := range upgrades {
		if names.deployments[u.Deployment] == nil {
			id := rendered(s.deployments[u.Deployment].id)
			names.deployments[u.Deployment] = append([]byte(`{"deployment_id":`), id...)
		}
		p := s.packages[u.Package]
		if names.releases[u.Package] == nil {
			names.releases[u.Package] = make([][]byte, len(p.releases))
		}
		if names.releases[u.Package][u.Release] == nil {
			names.releases[u.Package][u.Release] = rendered(wire.UpgradeView{
				Ecosystem: p.ecosystem, Package: p.name, Version: p.releases[u.Release].version.String(),
			})[len(noDeployment):]
		}
	}
	return names
}

func rendered(v any) []byte { return wire.JSON(200, v).Body }
