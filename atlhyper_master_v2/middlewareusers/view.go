package middlewareusers

import (
	"math"
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/middleware"
)

// View 一处有哪几个服务在用，写成页面要的样子
func (u *Users) View(id string) []model.MiddlewareUser {
	out := []model.MiddlewareUser{}
	for _, one := range u.users[id] {
		row := model.MiddlewareUser{Namespace: one.Namespace, Service: one.Name, Environment: one.Environment, PerSecond: round(one.PerSecond), AvgMs: round(one.AvgMs), P95Ms: one.P95Ms,
			Databases: append([]string{}, one.Databases...), Addresses: append([]string{}, one.Addresses...)}
		if one.Count > 0 {
			row.ErrorPct = round(100 * float64(one.Errors) / float64(one.Count))
		}
		out = append(out, row)
	}
	return out
}

func round(v float64) float64 { return math.Round(v*100) / 100 }

// View 只从链路里看到的一处写成一套：没有它自己的数，写明为什么；它没有名字，地址另写在 TracesOnly 里（不是谁都能看）
func (p *Place) View(systems []middleware.System) model.MiddlewareSystem {
	return model.MiddlewareSystem{
		ID: p.ID, Kind: p.Kind, Status: model.MiddlewareStatusOf(model.MiddlewareStatusOnlyInTraces),
		Roles: []model.MiddlewareRole{}, Primaries: []string{}, Findings: []model.MiddlewareFinding{}, Instances: []model.MiddlewareInstance{},
		TracesOnly: &model.MiddlewareTracesOnly{Why: p.Why, Address: p.Address, Candidates: refsOf(p.Candidates, systems, nil)},
	}
}

// Refs 拓扑里的一个数据库节点是哪几处（见 Behind）
func (u *Users) Refs(caller, databaseNode string, systems []middleware.System) []model.MiddlewareRef {
	return refsOf(u.Behind(caller, databaseNode), systems, u.places)
}

func refsOf(ids []string, systems []middleware.System, places []Place) []model.MiddlewareRef {
	out := []model.MiddlewareRef{}
	for _, id := range ids {
		if i := slices.IndexFunc(systems, func(s middleware.System) bool { return s.ID == id }); i >= 0 {
			out = append(out, model.MiddlewareRef{ID: id, Kind: systems[i].Kind, Namespace: systems[i].Namespace, Name: systems[i].Name})
		} else if i := slices.IndexFunc(places, func(p Place) bool { return p.ID == id }); i >= 0 {
			out = append(out, model.MiddlewareRef{ID: id, Kind: places[i].Kind})
		}
	}
	return out
}
