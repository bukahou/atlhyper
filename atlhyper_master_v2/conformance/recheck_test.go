package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

type fakeRunner struct {
	reqs   []*model.CreateCommandRequest
	result *command.Result
	err    error
}

func (f *fakeRunner) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	f.reqs = append(f.reqs, req)
	return f.result, f.err
}

type fixedClock struct{ t time.Time }

func (c *fixedClock) now() time.Time { return c.t }

func recheckResult(t *testing.T, checkedAt time.Time, services ...apm.ServiceConformance) *command.Result {
	t.Helper()
	b, err := json.Marshal(apm.ConformanceReport{CheckedAt: checkedAt, WindowMinutes: 15, Full: true, Services: services})
	if err != nil {
		t.Fatal(err)
	}
	return &command.Result{Success: true, Output: string(b)}
}

// 现查交回这个服务的体检（查的时刻是现查的）；指令是 web 来源的 check_conformance、带服务名
func TestRecheck_ReturnsFreshView(t *testing.T) {
	clock := &fixedClock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	runner := &fakeRunner{result: recheckResult(t, clock.t, apm.ServiceConformance{Namespace: "shop", Name: "gateway", Environment: "dev",
		ResourceKeys: []string{"service.name"}})}
	r := NewRechecker(runner, clock.now)
	v, err := r.Recheck(context.Background(), "cluster-a", "shop", "gateway", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != model.ConformanceStatusOK || v.CheckedAt != "2026-12-01T03:00:00Z" || v.Service == nil || v.Service.Environment != "dev" {
		t.Fatalf("现查的结果：%+v", v)
	}
	req := runner.reqs[0]
	if req.Action != command.ActionCheckConformance || req.Source != command.SourceWeb || req.ClusterID != "cluster-a" || req.Params["service"] != "gateway" {
		t.Errorf("下发的指令：%+v", req)
	}
}

// 限频在后端：同一集群同一服务名 1 分钟内第二次不下发（给还要等多久），过了 1 分钟可以；别的服务名、别的集群不受影响；
// 失败的那一次也占名额（挡住连点与重试）
func TestRecheck_RateLimitedPerService(t *testing.T) {
	clock := &fixedClock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	runner := &fakeRunner{err: model.ErrClusterOffline}
	r := NewRechecker(runner, clock.now)
	if _, err := r.Recheck(context.Background(), "cluster-a", "shop", "gateway", nil, true); !errors.Is(err, model.ErrClusterOffline) {
		t.Fatalf("集群不在线原样返回：%v", err)
	}
	runner.err, runner.result = nil, recheckResult(t, clock.t)
	clock.t = clock.t.Add(20 * time.Second)
	_, err := r.Recheck(context.Background(), "cluster-a", "other-ns", "gateway", nil, true)
	var tooSoon *RecheckTooSoonError
	if !errors.As(err, &tooSoon) || !errors.Is(err, ErrRecheckTooSoon) || tooSoon.RetryAfter != 40*time.Second {
		t.Fatalf("1 分钟内同一服务名第二次：%v", err)
	}
	if len(runner.reqs) != 1 {
		t.Fatalf("超了限频不下发指令，实际下发 %d 条", len(runner.reqs))
	}
	if _, err := r.Recheck(context.Background(), "cluster-a", "shop", "checkout", nil, true); err != nil {
		t.Errorf("别的服务名不受影响：%v", err)
	}
	if _, err := r.Recheck(context.Background(), "cluster-b", "shop", "gateway", nil, true); err != nil {
		t.Errorf("别的集群不受影响：%v", err)
	}
	clock.t = clock.t.Add(40 * time.Second)
	if _, err := r.Recheck(context.Background(), "cluster-a", "shop", "gateway", nil, true); err != nil {
		t.Errorf("满 1 分钟可以再查：%v", err)
	}
	if len(r.last) != 3 {
		t.Errorf("过了间隔的记录清掉，留 3 条，实际 %d", len(r.last))
	}
}

// Agent 执行失败只给类别；参数不合格不占名额、不下发
func TestRecheck_AgentFailureAndInvalid(t *testing.T) {
	clock := &fixedClock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	runner := &fakeRunner{result: &command.Result{Success: false, Code: command.CodeUnavailable, Error: "dial tcp: refused"}}
	r := NewRechecker(runner, clock.now)
	_, err := r.Recheck(context.Background(), "cluster-a", "shop", "gateway", nil, true)
	var agentErr *RecheckAgentError
	if !errors.As(err, &agentErr) || agentErr.Code != command.CodeUnavailable {
		t.Fatalf("Agent 执行失败：%v", err)
	}
	long := make([]byte, 300)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := r.Recheck(context.Background(), "cluster-a", "shop", string(long), nil, true); !errors.Is(err, model.ErrInvalidCommand) || len(runner.reqs) != 1 {
		t.Errorf("服务名超长：不下发，%v（下发 %d 条）", err, len(runner.reqs))
	}
}
