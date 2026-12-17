package command

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

type fakeRuntimeRepo struct {
	service, namespace, start string
	env                       *string
	since                     time.Duration
}

func (f *fakeRuntimeRepo) LatestRuntimeByService(context.Context) ([]apm.ServiceRuntimeNow, error) {
	return nil, nil
}

func (f *fakeRuntimeRepo) GetRuntime(_ context.Context, service, namespace string, env *string, since time.Duration, start, _ string) (*apm.RuntimeData, error) {
	f.service, f.namespace, f.env, f.since, f.start = service, namespace, env, since, start
	return &apm.RuntimeData{Language: apm.RuntimeLangGo}, nil
}

func TestExecute_QueryMetrics_Runtime(t *testing.T) {
	repo := &fakeRuntimeRepo{}
	svc := newTestService(nil, nil, &mock.MetricsQueryRepository{})
	svc.runtimeQueryRepo = repo
	run := func(params map[string]any) *command.Result {
		return svc.Execute(context.Background(), &command.Command{ID: "c", Action: command.ActionQueryMetrics, Source: command.SourceWeb, Params: params})
	}
	if r := run(map[string]any{"sub_action": command.MetricsGetRuntime, "service": "checkout", "namespace": "shop"}); !r.Success || repo.service != "checkout" || repo.namespace != "shop" || repo.since != time.Hour {
		t.Fatalf("默认看 1 小时：%+v %+v", r, repo)
	}
	if repo.env != nil {
		t.Errorf("不给环境 = 全部环境：%v", *repo.env)
	}
	if r := run(map[string]any{"sub_action": command.MetricsGetRuntime, "service": "checkout", "namespace": "shop", "env": ""}); !r.Success || repo.env == nil || *repo.env != "" {
		t.Errorf("给空串 = 未标环境：%+v %v", r, repo.env)
	}
	if r := run(map[string]any{"sub_action": command.MetricsGetRuntime, "service": "checkout", "start_time": "2026-12-01T00:00:00Z", "end_time": "2026-12-01T06:00:00Z"}); !r.Success || repo.start != "2026-12-01T00:00:00Z" {
		t.Fatalf("绝对时间：%+v", repo)
	}
	if r := run(map[string]any{"sub_action": command.MetricsGetRuntime}); r.Success {
		t.Error("缺 service 不执行")
	}
	svc.runtimeQueryRepo = nil
	if r := run(map[string]any{"sub_action": command.MetricsGetRuntime, "service": "checkout"}); r.Success || r.Code != command.CodeNotConfigured {
		t.Errorf("没接 ClickHouse：%+v", r)
	}
}
