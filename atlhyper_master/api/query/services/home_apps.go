package services

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
)

// HomeApps 依赖图上的一个框一行
func HomeApps(m *model.ServiceMapView) []model.HomeApp {
	nodes := make(map[string]*model.ServiceMapNode, len(m.Nodes))
	for i := range m.Nodes {
		nodes[m.Nodes[i].ID] = &m.Nodes[i]
	}
	out := []model.HomeApp{}
	for _, b := range m.Boxes {
		if app := homeAppOf(b, nodes); len(app.Services) > 0 {
			out = append(out, app)
		}
	}
	rank := func(a model.HomeApp) appRank {
		return appRank{tone: a.Tone, envGroup: a.EnvGroup, rps: a.RPS, app: a.App}
	}
	slices.SortStableFunc(out, func(a, b model.HomeApp) int { return compareApps(rank(a), rank(b)) })
	return out
}

func homeAppOf(b model.ServiceMapBox, nodes map[string]*model.ServiceMapNode) model.HomeApp {
	app := model.HomeApp{App: b.Title, Outside: b.Outside, EnvGroup: b.EnvGroup, Environments: b.Environments, Services: []model.HomeAppService{}, Entries: []string{}}
	tiles := slices.Clone(b.Tiles)
	slices.SortStableFunc(tiles, func(x, y model.ServiceMapTile) int { return cmp.Compare(x.Column, y.Column) })
	var own []*model.ServiceMapNode // 框里自己的服务；借来说明谁调谁的不算
	at := map[string]int{}
	var tones []model.Tone
	for _, t := range tiles {
		n := nodes[t.NodeID]
		if n == nil || n.Kind != "service" || t.Guest {
			continue
		}
		at[t.Key] = len(own)
		own, tones = append(own, n), append(tones, n.Status.Tone)
		app.Services = append(app.Services, model.HomeAppService{Namespace: n.Namespace, Name: n.Name, Environment: n.Environment, Status: n.Status})
	}
	app.Tone, app.Troubled, app.Unknown = healthOf(tones)
	members := make([]appMember, len(own))
	for i, n := range own {
		members[i].rps = n.RPS
	}
	for _, l := range b.Links {
		_, inside := at[l.Source]
		if target, ok := at[l.Target]; ok && inside && l.Source != l.Target {
			members[target].called = true
		}
	}
	for _, i := range receivers(members) {
		app.Entries = append(app.Entries, own[i].Name)
		app.RPS += own[i].RPS
		app.P95Ms = max(app.P95Ms, own[i].P95Ms)
	}
	app.RPS = apm.RoundRPS(app.RPS)
	return app
}
