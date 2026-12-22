package command

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

type fakeGenAIRepo struct {
	opts        repository.GenAIQueryOptions
	traceID     string
	withContent bool
}

func (f *fakeGenAIRepo) ListCalls(_ context.Context, o repository.GenAIQueryOptions) (*apm.GenAICallList, error) {
	f.opts = o
	return &apm.GenAICallList{Calls: []apm.GenAICallRow{{TraceID: "t1", Service: "chatbot"}}}, nil
}

func (f *fakeGenAIRepo) DailyUsage(_ context.Context, o repository.GenAIQueryOptions) ([]apm.GenAIDailyUsage, error) {
	f.opts = o
	return []apm.GenAIDailyUsage{{Service: "chatbot", Calls: 3}}, nil
}

func (f *fakeGenAIRepo) GetCall(_ context.Context, traceID, service string, withContent bool) (*apm.GenAICallSpans, error) {
	f.traceID, f.withContent = traceID, withContent
	return &apm.GenAICallSpans{TraceID: traceID, Service: service}, nil
}

func TestExecute_QueryTraces_GenAI(t *testing.T) {
	repo := &fakeGenAIRepo{}
	svc := newTestService(&mock.TraceQueryRepository{}, nil, nil)
	svc.genaiQueryRepo = repo
	run := func(params map[string]any) *command.Result {
		return svc.Execute(context.Background(), &command.Command{ID: "c", Action: command.ActionQueryTraces, Source: command.SourceWeb, Params: params})
	}
	if r := run(map[string]any{"sub_action": command.TraceGenAICalls, "service": "chatbot"}); !r.Success || repo.opts.Service != "chatbot" || repo.opts.Since != 24*time.Hour {
		t.Fatalf("调用列表默认看 24 小时：%+v %+v", r, repo.opts)
	}
	if r := run(map[string]any{"sub_action": command.TraceGenAIUses, "since": "168h"}); !r.Success || repo.opts.Since != 168*time.Hour {
		t.Fatalf("每天的用量：%+v", repo.opts)
	}
	if r := run(map[string]any{"sub_action": command.TraceGenAICall, "service": "chatbot", "trace_id": "t9"}); !r.Success || repo.traceID != "t9" || repo.withContent {
		t.Fatalf("一次调用不带内容：%+v", r)
	}
	if r := run(map[string]any{"sub_action": command.TraceGenAIContent, "service": "chatbot", "trace_id": "t9"}); !r.Success || !repo.withContent {
		t.Fatalf("查内容：%+v", r)
	}
	svc.genaiQueryRepo = nil
	if r := run(map[string]any{"sub_action": command.TraceGenAICalls}); r.Success || r.Code != command.CodeNotConfigured {
		t.Errorf("没接 ClickHouse：%+v", r)
	}
}
