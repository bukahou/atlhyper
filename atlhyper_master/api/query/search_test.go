package query

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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
		Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "worker-1", Ready: "False"}}},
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

type searchStore struct {
	datahub.Store
	snap *cluster.ClusterSnapshot
	err  error
}

func (s searchStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, s.err }

type failingIncidents struct{ aiops.Engine }

func (failingIncidents) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, errors.New("db down")
}

// 一类读失败只少那一类并标出来；Pod 给原因代码与阶段（页面翻译），颜色与 Pod 清单同一规则
func TestSearch_PartialAndPodStatus(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{{
		Summary:    cluster.PodSummary{Name: "web-1", Namespace: "shop"},
		Status:     cluster.PodStatus{Phase: "Running"},
		Containers: []cluster.PodContainerDetail{{Name: "app", State: "waiting", StateReason: "CrashLoopBackOff"}},
	}}}
	res, err := NewSearchQuery(searchStore{snap: snap}, failingIncidents{}).Search(context.Background(), "c1", "web", 10, true)
	if err != nil {
		t.Fatalf("事件读失败不应整个失败：%v", err)
	}
	if !slices.Equal(res.Unavailable, []string{model.SearchSourceIncidents}) || len(res.Hits) != 1 {
		t.Fatalf("结果：%+v", res)
	}
	h := res.Hits[0]
	if h.Tone != "crit" || h.Subtitle.Params["reason"] != "CrashLoopBackOff" || h.Subtitle.Params["phase"] != "Running" || h.Subtitle.Params["status"] != "" {
		t.Errorf("Pod：%+v", h)
	}

	res, err = NewSearchQuery(searchStore{err: errors.New("store down")}, nil).Search(context.Background(), "c1", "web", 10, true)
	if err != nil || !slices.Equal(res.Unavailable, []string{model.SearchSourceResources}) {
		t.Errorf("快照读失败：%+v %v", res, err)
	}
}

type fakeErrorSource struct {
	groups []model.ErrorGroupBrief
	err    error
}

func (f fakeErrorSource) SearchCandidates(context.Context, string) ([]model.ErrorGroupBrief, error) {
	return f.groups, f.err
}

// ⌘K 也搜错误：按服务、错误类型、出错的操作匹配，结果指向错误详情（指纹）；读失败只少这一类
func TestSearch_ErrorGroups(t *testing.T) {
	src := fakeErrorSource{groups: []model.ErrorGroupBrief{
		{Fingerprint: "0123456789abcdef", Service: "checkout", Namespace: "shop", Type: "context.DeadlineExceeded", Operation: "POST /reserve"},
		{Fingerprint: "fedcba9876543210", Service: "web", Namespace: "shop", Type: "", Operation: "GET /"},
	}}
	q := NewSearchQuery(searchStore{snap: &cluster.ClusterSnapshot{}}, nil)
	q.SetErrorSource(src)
	res, err := q.Search(context.Background(), "c1", "deadline", 10, true)
	if err != nil || len(res.Hits) != 1 {
		t.Fatalf("按错误类型：%+v %v", res, err)
	}
	h := res.Hits[0]
	if h.Kind != model.SearchError || h.Entity.ID != "0123456789abcdef" || h.Label != "context.DeadlineExceeded" || h.Subtitle.Params["service"] != "checkout" || h.Subtitle.Params["operation"] != "POST /reserve" {
		t.Errorf("错误的结果：%+v", h)
	}
	if res, _ := q.Search(context.Background(), "c1", "reserve", 10, true); len(res.Hits) != 1 {
		t.Errorf("按出错的操作：%+v", res)
	}
	if res, _ := q.Search(context.Background(), "c1", "GET /", 10, true); len(res.Hits) != 1 || res.Hits[0].Label != "GET /" {
		t.Errorf("没有错误类型时标题用出错的操作：%+v", res)
	}
	q.SetErrorSource(fakeErrorSource{err: errors.New("db down")})
	if res, err := q.Search(context.Background(), "c1", "deadline", 10, true); err != nil || !slices.Equal(res.Unavailable, []string{model.SearchSourceErrors}) {
		t.Errorf("读失败只少这一类：%+v %v", res, err)
	}
}

// 调用别人出的错：0 级既看不到也搜不到被调的路径（只按服务、错误类型找得到）；有 traces.read 的同一搜索拿得到（阳性对照）
func TestSearch_ErrorGroups_CallPathHiddenForVisitors(t *testing.T) {
	q := NewSearchQuery(searchStore{snap: &cluster.ClusterSnapshot{}}, nil)
	q.SetErrorSource(fakeErrorSource{groups: []model.ErrorGroupBrief{
		{Fingerprint: "0123456789abcdef", Service: "gateway", Namespace: "shop", Operation: "POST /hooks/T0KEN/notify", Call: true},
	}})
	ctx := context.Background()
	if res, _ := q.Search(ctx, "c1", "hooks", 10, false); len(res.Hits) != 0 {
		t.Errorf("0 级按被调的路径搜到了：%+v", res.Hits)
	}
	res, _ := q.Search(ctx, "c1", "gateway", 10, false)
	var hit *model.SearchHit
	for i := range res.Hits {
		if res.Hits[i].Kind == model.SearchError {
			hit = &res.Hits[i]
		}
	}
	if hit == nil {
		t.Fatalf("0 级按服务应搜得到这一种：%+v", res.Hits)
	}
	if strings.Contains(hit.Label, "hooks") || strings.Contains(fmt.Sprint(hit.Subtitle.Params), "hooks") || hit.Subtitle.Code != model.SearchSubtitleErrorCall {
		t.Errorf("0 级的结果里不能有被调的路径：%+v", *hit)
	}
	if res, _ := q.Search(ctx, "c1", "hooks", 10, true); len(res.Hits) != 1 || res.Hits[0].Subtitle.Params["operation"] != "POST /hooks/T0KEN/notify" {
		t.Errorf("有 traces.read 时按路径搜得到、写出路径：%+v", res.Hits)
	}
}
