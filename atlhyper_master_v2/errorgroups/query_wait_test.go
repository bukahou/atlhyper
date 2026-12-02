package errorgroups

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// slowAgent 放行前一直不回结果
type slowAgent struct{ release chan struct{} }

func (a *slowAgent) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	<-a.release
	return &command.Result{Success: true, Output: `{"logs":[]}`}, nil
}

// 调用方到期先返回；还在跑的查询照常进缓存，下一次直接用
func TestAgentQuery_CallerStopsWaitingButResultIsCached(t *testing.T) {
	agent := &slowAgent{release: make(chan struct{})}
	q := newAgentQuery(agent, time.Now)
	p := command.QueryLogsParams{TraceID: "0123456789abcdef0123456789abcdef", Limit: 10}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := q.logs(ctx, "c1", p, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("到期应先返回 DeadlineExceeded：%v", err)
	}

	close(agent.release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		res, err := q.logs(context.Background(), "c1", p, time.Minute)
		if err == nil && res != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("放行后应拿到结果：%v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
