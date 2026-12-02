package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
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
		Ingresses: []cluster.Ingress{{Summary: cluster.IngressSummary{Namespace: "shop"}, Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{
			{Host: "shop.example.com", Paths: []cluster.IngressPath{{Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "web"}}}}},
			{Host: "shop.example.com", Paths: []cluster.IngressPath{{Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "api"}}}}},
		}}}},
	}
	var got []model.SearchHit
	searchSnapshot(snap, func(name string, h model.SearchHit) { got = append(got, h) })
	if len(got) != 2 || got[0].Kind != model.SearchNode || got[0].Tone != "crit" || got[1].Kind != model.SearchIngress {
		t.Errorf("节点没就绪标出来、入口域名去重：%+v", got)
	}

	withSvc := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "ops", Name: "controller"}, Selector: map[string]string{"app": "c"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "s"}},
			{Summary: cluster.ServiceSummary{Namespace: "ops", Name: "external"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout"}}},
	}
	var svcHits []string
	searchSnapshot(withSvc, func(name string, h model.SearchHit) {
		if h.Kind == model.SearchService {
			svcHits = append(svcHits, h.Entity.Namespace+"/"+h.Entity.Name)
		}
	})
	if len(svcHits) != 2 || svcHits[0] != "shop/checkout" || svcHits[1] != "ops/controller" {
		t.Errorf("服务：链路里的，加上没有链路、带选择器的 K8s Service（各一次）：%v", svcHits)
	}
}
