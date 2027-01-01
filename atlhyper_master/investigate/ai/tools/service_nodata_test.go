package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// viewPage 服务详情页那一份：照给
type viewPage struct{ view *model.ServiceDetailView }

func (p viewPage) GetServiceDetail(context.Context, string, string, string, *model.APMWindow, *string) (*model.ServiceDetailView, error) {
	return p.view, nil
}

func queryServiceOf(t *testing.T, v *model.ServiceDetailView) map[string]any {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(serviceTools(Deps{Services: viewPage{v}})...)
	out, err := execTool(context.Background(), reg, "c1", allowAll, "query_service", `{"namespace":"shop","name":"gateway"}`)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// 没有数的项不给（不给 0），note 分得清是哪一种没有；有数时照给
func TestQueryService_NoDataIsNotZero(t *testing.T) {
	numbers := []string{"rps", "errorPct", "p50Ms", "p95Ms", "p99Ms"}
	row := model.ServiceRow{Namespace: "shop", Name: "gateway-dev"}
	withData := row
	withData.Traced, withData.RPS, withData.P95Ms = true, 12, 90
	for name, c := range map[string]struct {
		view   model.ServiceDetailView
		has    bool
		traced bool
		note   string
	}{
		"有数（对照）":    {model.ServiceDetailView{Service: withData, SeenInTraces: true}, true, true, ""},
		"按 K8s 名认到": {model.ServiceDetailView{Service: withData, SeenInTraces: true, ViaK8sService: &model.ServiceNameRef{Namespace: "shop", Name: "gateway"}}, true, true, "shop/gateway-dev"},
		"这段时间没有请求":  {model.ServiceDetailView{Service: row, SeenInTraces: true}, false, true, "这段时间里没有请求"},
		"要先选环境":     {model.ServiceDetailView{Service: row, SeenInTraces: true, EnvironmentRequired: true, Environments: []model.ServiceEnvironment{{Name: "dev"}, {Name: "prod"}}}, false, true, "给 environment"},
		"没有链路数据":    {model.ServiceDetailView{Service: model.ServiceRow{Namespace: "shop", Name: "queue"}}, false, false, "没有链路数据"},
	} {
		got := queryServiceOf(t, &c.view)
		for _, k := range numbers {
			if _, ok := got[k]; ok != c.has {
				t.Errorf("%s：%s 给没给 = %v，应为 %v", name, k, ok, c.has)
			}
		}
		if got["traced"] != c.traced {
			t.Errorf("%s：traced = %v", name, got["traced"])
		}
		note, _ := got["note"].(string)
		if c.note == "" && note != "" || !strings.Contains(note, c.note) {
			t.Errorf("%s：note = %q，要说到 %q", name, note, c.note)
		}
	}
	if got := queryServiceOf(t, &model.ServiceDetailView{Service: row, EnvironmentRequired: true, SeenInTraces: true, Environments: []model.ServiceEnvironment{{Name: "dev"}, {Name: "prod"}}}); len(got["environments"].([]any)) != 2 {
		t.Errorf("列出有哪几个环境：%v", got["environments"])
	}
	// 别的服务调它、调用方记了的照给
	called := model.ServiceDetailView{Service: model.ServiceRow{Namespace: "shop", Name: "queue"}, Callers: []model.ServiceCall{{Name: "gateway", RPS: 3}}}
	if got := queryServiceOf(t, &called); len(got["callers"].([]any)) != 1 {
		t.Errorf("没有链路数据的服务，调用方记的照给：%v", got)
	}
}

// 最近一次发布之后有没有变差：写成话，与服务页同一份；没有发布的不给这一项
func TestQueryService_LastRelease(t *testing.T) {
	before := 52.0
	view := &model.ServiceDetailView{Service: model.ServiceRow{Namespace: "shop", Name: "gateway", Traced: true, Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceReleaseWorse}},
		Release: &model.ReleaseOutcome{At: "2026-12-26T06:28:00Z", State: model.ReleaseStillWorse, Worse: []model.ReleaseWorseMetric{{Kind: model.ReleaseWorseSlower, Metric: "p95Ms", Before: &before, After: 193, Minutes: 30}}}}
	got, _ := queryServiceOf(t, view)["lastRelease"].(map[string]any)
	if got["at"] != "2026-12-26T06:28:00Z" || got["after"] != "之后变慢了（P95 从 52 毫秒变成 193 毫秒，和发布前 30 分钟比），现在还没好" {
		t.Errorf("%+v", got)
	}
	view.Release = nil
	if v, ok := queryServiceOf(t, view)["lastRelease"]; ok {
		t.Errorf("没有发布：%+v", v)
	}
}

// 问得比 ClickHouse 留的更早时，写明接口与调用从哪一刻起才有数；都有数时不写
func TestQueryService_OperationsKeptShorter(t *testing.T) {
	from := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	v := &model.ServiceDetailView{SeenInTraces: true, Service: model.ServiceRow{Name: "gateway", Namespace: "shop", Traced: true, RPS: 2}, OperationsFrom: &from}
	if note, _ := queryServiceOf(t, v)["note"].(string); !strings.Contains(note, "2026-12-13T09:00:00Z") {
		t.Errorf("note：%q", note)
	}
	v.OperationsFrom = nil
	if note, _ := queryServiceOf(t, v)["note"].(string); strings.Contains(note, "接口与调用关系从") {
		t.Errorf("都有数：%q", note)
	}
}
