package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

func TestRankHits(t *testing.T) {
	var hits []scoredHit
	add := func(name string, h model.SearchHit) {
		if s := matchScore(name, "api"); s > 0 {
			hits = append(hits, scoredHit{hit: h, score: s})
		}
	}
	add("api", model.SearchHit{Kind: "service", Label: "api", Entity: model.SearchEntity{Name: "api"}})
	add("api-7f", model.SearchHit{Kind: "pod", Label: "api-7f", Entity: model.SearchEntity{Name: "api-7f"}})
	add("api-9x", model.SearchHit{Kind: "pod", Label: "api-9x", Entity: model.SearchEntity{Name: "api-9x"}, Tone: "crit"})
	add("my-api", model.SearchHit{Kind: "workload", Label: "my-api", Entity: model.SearchEntity{Name: "my-api"}})
	add("db", model.SearchHit{Kind: "pod", Label: "db"})
	r := rankHits(hits, 3)
	want := []string{"api", "api-9x", "api-7f"}
	if len(r.Hits) != 3 || !r.Truncated {
		t.Fatalf("截到 3 条：%+v", r)
	}
	for i, w := range want {
		if r.Hits[i].Label != w {
			t.Errorf("第 %d 条：期望 %s，实际 %s（完全相同 > 前缀，同分出问题的在前）", i, w, r.Hits[i].Label)
		}
	}
}

func TestSearchSnapshot(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Nodes:     []cluster.Node{{Summary: cluster.NodeSummary{Name: "worker-1", Ready: "False"}}},
		Ingresses: []cluster.Ingress{{Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: "shop.example.com"}, {Host: "shop.example.com"}}}}},
	}
	var got []model.SearchHit
	searchSnapshot(snap, func(name string, h model.SearchHit) { got = append(got, h) })
	if len(got) != 2 || got[0].Kind != model.SearchNode || got[0].Tone != "crit" || got[1].Kind != model.SearchIngress {
		t.Errorf("节点没就绪标出来、入口域名去重：%+v", got)
	}
}
