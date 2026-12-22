package command

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

type fakeRechecker struct{ service string }

func (f *fakeRechecker) RecheckService(_ context.Context, service string) (*apm.ConformanceReport, error) {
	f.service = service
	return &apm.ConformanceReport{CheckedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), Full: true,
		Services: []apm.ServiceConformance{{Namespace: "shop", Name: service}}}, nil
}

// check_conformance：服务名交给现查、结果原样交回；不给服务名的拒绝；没接 ClickHouse 时失败；来源只能是 web
func TestExecute_CheckConformance(t *testing.T) {
	rc := &fakeRechecker{}
	svc := newTestService(nil, nil, nil)
	svc.conformance = rc
	res := svc.Execute(context.Background(), &command.Command{ID: "c1", Action: command.ActionCheckConformance, Source: command.SourceWeb,
		Params: command.CheckConformanceParams{Service: "gateway"}.ToParams()})
	if !res.Success || rc.service != "gateway" || !strings.Contains(res.Output, `"name":"gateway"`) {
		t.Fatalf("现查这个服务、交回结果：%+v（查的 %q）", res, rc.service)
	}
	if res := svc.Execute(context.Background(), &command.Command{ID: "c2", Action: command.ActionCheckConformance, Source: command.SourceWeb,
		Params: map[string]any{}}); res.Success || res.Code != command.CodeInvalidParams {
		t.Errorf("没有服务名要拒绝：%+v", res)
	}
	if res := svc.Execute(context.Background(), &command.Command{ID: "c3", Action: command.ActionCheckConformance, Source: command.SourceAI,
		Params: command.CheckConformanceParams{Service: "gateway"}.ToParams()}); res.Success {
		t.Errorf("AI 不能发起：%+v", res)
	}
	none := newTestService(nil, nil, nil)
	if res := none.Execute(context.Background(), &command.Command{ID: "c4", Action: command.ActionCheckConformance, Source: command.SourceWeb,
		Params: command.CheckConformanceParams{Service: "gateway"}.ToParams()}); res.Success {
		t.Errorf("没接 ClickHouse 时失败：%+v", res)
	}
}
