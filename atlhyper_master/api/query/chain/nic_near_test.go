package chain

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 开始前后几分钟里哪台节点的网口断过：写哪台、几次、什么时候；断了没连回来的另一种说法；很多台一起断的只写一句
func TestWithNICDropsNear(t *testing.T) {
	start := nicFrom.Add(30 * time.Minute)
	node := func(name string, downNow bool, drops ...time.Duration) metrics.NodeMetrics {
		c := dayCarrier()
		for _, d := range drops {
			at := start.Add(d)
			c.Recent = append(c.Recent, metrics.CarrierDrop{At: at, After: at.Add(-15 * time.Second), Times: 1})
		}
		if downNow {
			c.DownSince = &c.Recent[len(c.Recent)-1].At
		}
		return metrics.NodeMetrics{NodeName: name, Networks: []metrics.NodeNetwork{{Interface: "eno1", Up: !downNow, Carrier: c}, {Interface: "lxc1", Up: true, Carrier: c}}}
	}
	at := func(d time.Duration) string { return start.Add(d).Format(time.RFC3339) }
	const s = time.Second
	recorded := func(name string, times int, d time.Duration) model.ChangeItem {
		detail, _ := json.Marshal(map[string]any{"nic": "eno1", "times": times})
		return model.ChangeItem{Kind: changes.KindNodeNICDown, At: at(d), Entity: model.ChangeEntity{Key: aiops.EntityKey("", "node", name), Kind: "node", Name: name}, Detail: detail}
	}
	for name, c := range map[string]struct {
		nodes []metrics.NodeMetrics
		rows  []model.ChangeItem
		want  []model.Phrase
	}{
		"别的节点三十秒里断了三次": {nodes: []metrics.NodeMetrics{node("node-1", false), node("node-2", false, -40*s, -25*s, -10*s)},
			want: []model.Phrase{model.NewPhrase(phrases.CodeIncidentNICDropped, map[string]any{"node": "node-2", "count": 3, "at": at(-40 * s)})}},
		"断了还没连回来": {nodes: []metrics.NodeMetrics{node("node-2", true, 60*s)},
			want: []model.Phrase{model.NewPhrase(phrases.CodeIncidentNICDown, map[string]any{"node": "node-2", "at": at(60 * s)})}},
		"早半小时、晚半小时的不算": {nodes: []metrics.NodeMetrics{node("node-2", false, -29*time.Minute, 29*time.Minute)}},
		"三台一起断": {nodes: []metrics.NodeMetrics{node("node-1", false, 5*s), node("node-2", false, -5*s), node("node-3", false, 5*s)},
			want: []model.Phrase{model.NewPhrase(phrases.CodeIncidentNICDroppedNodes, map[string]any{"count": 3, "at": at(-5 * s)})}},
		"快照里已经没有这台节点，按记下的": {nodes: []metrics.NodeMetrics{node("node-1", false)}, rows: []model.ChangeItem{recorded("node-2", 2, -30*s), recorded("node-2", 1, -20*time.Minute)},
			want: []model.Phrase{model.NewPhrase(phrases.CodeIncidentNICDropped, map[string]any{"node": "node-2", "count": 2, "at": at(-30 * s)})}},
		"快照盖得住的不重复数": {nodes: []metrics.NodeMetrics{node("node-2", false, -30*s, -15*s)}, rows: []model.ChangeItem{recorded("node-2", 1, -30*s)},
			want: []model.Phrase{model.NewPhrase(phrases.CodeIncidentNICDropped, map[string]any{"node": "node-2", "count": 2, "at": at(-30 * s)})}},
	} {
		chain := &model.IncidentChain{Window: nicWindow, Brief: emptyBrief()}
		snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MetricsNodes: c.nodes}}
		WithNICDropsNear(chain, &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: start}}, snap, func(from, to time.Time) []model.ChangeItem {
			return slices.DeleteFunc(slices.Clone(c.rows), func(r model.ChangeItem) bool {
				at, _ := time.Parse(time.RFC3339, r.At)
				return at.Before(from) || at.After(to)
			})
		})
		if len(c.want) == 0 {
			c.want = []model.Phrase{}
		}
		if got, want := asJSON(chain.Brief.Nearby), asJSON(c.want); got != want {
			t.Errorf("%s：%s，应为 %s", name, got, want)
		}
	}
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
