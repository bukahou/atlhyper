package services

import "AtlHyper/atlhyper_master/shared/model"

// focusOf 没点过时看哪一块：每组环境各一个，另有一个不分环境的（EnvGroup 空串）；只有别的框的服务与数据库时那一组没有
func focusOf(m *model.ServiceMapView) []model.ServiceMapFocus {
	nodes := make(map[string]*model.ServiceMapNode, len(m.Nodes))
	for i := range m.Nodes {
		nodes[m.Nodes[i].ID] = &m.Nodes[i]
	}
	groups, boxes := []string{""}, map[string][]model.ServiceMapBox{"": m.Boxes}
	for _, b := range m.Boxes {
		if b.EnvGroup == "" {
			continue
		}
		if _, ok := boxes[b.EnvGroup]; !ok {
			groups = append(groups, b.EnvGroup)
		}
		boxes[b.EnvGroup] = append(boxes[b.EnvGroup], b)
	}
	out := []model.ServiceMapFocus{}
	for _, g := range groups {
		if f, ok := focusIn(boxes[g], nodes); ok {
			f.EnvGroup = g
			out = append(out, f)
		}
	}
	return out
}

// focusIn 出问题的第一块；都正常时是排最前的框里最忙的服务
func focusIn(boxes []model.ServiceMapBox, nodes map[string]*model.ServiceMapNode) (model.ServiceMapFocus, bool) {
	var busiest *model.ServiceMapTile
	for i, b := range boxes {
		for j := range b.Tiles {
			tile := &b.Tiles[j]
			node := nodes[tile.NodeID]
			if tile.Guest || node == nil || node.Kind != "service" {
				continue
			}
			if TroubleRank(node.Status.Tone) < TroubleRank(model.ToneOK) {
				return model.ServiceMapFocus{Box: b.ID, Tile: tile.Key}, true
			}
			if i == 0 && (busiest == nil || rpsOf(*tile) > rpsOf(*busiest)) {
				busiest = tile
			}
		}
	}
	if busiest == nil {
		return model.ServiceMapFocus{}, false
	}
	return model.ServiceMapFocus{Box: boxes[0].ID, Tile: busiest.Key}, true
}
