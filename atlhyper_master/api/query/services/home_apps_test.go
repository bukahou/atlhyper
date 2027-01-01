package services

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 互相调成一圈、分不出谁收外面的：取最忙的那个；全都还说不准的不写成正常
func TestHomeApps_Loop(t *testing.T) {
	node := func(id string, rps float64) model.ServiceMapNode {
		return model.ServiceMapNode{ID: id, Kind: "service", Name: id, RPS: rps, P95Ms: rps * 10, Status: model.ViewStatus{Tone: model.ToneUnknown}}
	}
	m := &model.ServiceMapView{Nodes: []model.ServiceMapNode{node("a", 1), node("b", 4), node("guest", 9), {ID: "db", Kind: "database", RPS: 50}},
		Boxes: []model.ServiceMapBox{{Title: "ring", EnvGroup: "production", Tiles: []model.ServiceMapTile{{Key: "a", NodeID: "a"}, {Key: "b", NodeID: "b"}, {Key: "guest", NodeID: "guest", Guest: true}, {Key: "db", NodeID: "db"}},
			Links: []model.ServiceMapBoxed{{Source: "a", Target: "b"}, {Source: "b", Target: "a"}, {Source: "a", Target: "db"}}},
			{Title: "only-db", Tiles: []model.ServiceMapTile{{Key: "db", NodeID: "db"}}}}}
	apps := HomeApps(m)
	if len(apps) != 1 || apps[0].RPS != 4 || apps[0].P95Ms != 40 || len(apps[0].Services) != 2 || apps[0].Tone != model.ToneUnknown || apps[0].Unknown != 2 {
		t.Errorf("%+v", apps)
	}
}
