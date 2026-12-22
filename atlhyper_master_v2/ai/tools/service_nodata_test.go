package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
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
