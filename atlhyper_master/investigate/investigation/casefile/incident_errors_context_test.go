package casefile

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// errorsAgent 装成 Agent：按 groups 回答错误分组；fail 时说查询失败
type errorsAgent struct {
	groups []apm.ErrorGroupStat
	fail   bool
	asked  int
}

func (a *errorsAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	a.asked++
	if req.Action != command.ActionQueryTraces {
		return nil, errors.New("没想到的指令")
	}
	if a.fail {
		return &command.Result{Success: false, Code: command.CodeFailed, Error: "boom"}, nil
	}
	b, err := json.Marshal(apm.ErrorGroupsResult{Scheme: apm.ErrorGroupScheme, Groups: a.groups, ServiceRequests: map[string]int64{}})
	return &command.Result{Success: true, Output: string(b)}, err
}

var keyCheckoutTimeout = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "TimeoutError", Operation: "POST /checkout"}

func checkoutTimeouts(first time.Time) apm.ErrorGroupStat {
	return apm.ErrorGroupStat{ErrorGroupKey: keyCheckoutTimeout, Count: 40, Traces: 40, FirstAt: first, LastAt: first.Add(5 * time.Minute)}
}

// errorRateIncident checkout 的错误率超过门槛开的事件（02:00 开始、02:30 恢复，时间段固定）；错误合并的库是空的 = 每分钟那一次合并还没跑到
func errorRateIncident(t *testing.T, agent *errorsAgent, loc *codeLocatorFake) (*Sources, *time.Time) {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	inc := codeIncident()
	inc.Subject, inc.RootCause = "shop/deployment/checkout", "shop/service/checkout"
	incidents := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: "shop/service/checkout", EntityType: "service"}},
		Signals:  []*database.AIOpsIncidentSignal{{IncidentID: inc.ID, EntityKey: "shop/service/checkout", Metric: aiops.MetricAPMHighErrorRate, FirstSeen: codeT0, LastSeen: codeT0.Add(20 * time.Minute)}},
		Timeline: []*database.AIOpsIncidentTimeline{{IncidentID: inc.ID, Timestamp: codeT0.Add(30 * time.Minute), EventType: aiops.TimelineRecoveryStarted}},
	}
	e := &Sources{IncidentRepo: incidents}
	e.AnalysisAllow = casefiletest.AllowAll
	e.Code = NewCodeContext(loc, errorgroups.NewErrorGroupService(db.ErrorGroups, agent, nil, nil, nil), nil)
	at := codeT0.Add(time.Minute)
	e.Code.now = func() time.Time { return at }
	return e, &at
}

func assembledCode(t *testing.T, e *Sources) *codeEvidence {
	t.Helper()
	ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
	if err != nil || ev.code == nil {
		t.Fatalf("组装上下文：%v", err)
	}
	return ev.code
}

// 事件刚建立、错误合并还没把事件编号补到回合上：照样认出 checkout 的这种错误并对到代码，交报告时存得下新旧判断
func TestIncidentErrors_BeforeEpisodeIsRecorded(t *testing.T) {
	loc := &codeLocatorFake{views: map[string]*model.ErrorCodeView{errorgroups.Fingerprint(keyCheckoutTimeout): locatedView()}}
	e, _ := errorRateIncident(t, &errorsAgent{groups: []apm.ErrorGroupStat{checkoutTimeouts(codeT0.Add(-2 * time.Minute))}}, loc)
	code := assembledCode(t, e)
	if got := code.render(time.UTC); !strings.Contains(got, "服务 shop/checkout 的一种错误") || !strings.Contains(got, "internal/checkout/api.go:188") {
		t.Errorf("认出这种错误：\n%s", got)
	}
	if o := code.primaryOrigin(); o == nil || o.Service != "checkout" || o.Origin.Verdict != "preexisting" {
		t.Errorf("存进报告的新旧判断：%+v", o)
	}
}

// 第一次组装时还没有错误：说「没有」，2 分钟后再组装重新取、拿到新结果；拿到之后 10 分钟内用同一份，不再定位
func TestIncidentErrors_EmptyIsNotReused(t *testing.T) {
	agent := &errorsAgent{}
	loc := &codeLocatorFake{views: map[string]*model.ErrorCodeView{errorgroups.Fingerprint(keyCheckoutTimeout): locatedView()}}
	e, at := errorRateIncident(t, agent, loc)
	if got := assembledCode(t, e).render(time.UTC); !strings.Contains(got, "没有挂在它上面的错误") {
		t.Fatalf("还没有错误：\n%s", got)
	}
	agent.groups = []apm.ErrorGroupStat{checkoutTimeouts(codeT0.Add(-2 * time.Minute))}
	*at = at.Add(2 * time.Minute)
	e.Code.errs = freshErrors(t, agent) // 换一个没有查询缓存的错误合并：只看上下文自己留不留旧的
	first := assembledCode(t, e)
	if got := first.render(time.UTC); !strings.Contains(got, "服务 shop/checkout 的一种错误") {
		t.Fatalf("2 分钟后重新取：\n%s", got)
	}
	*at = at.Add(5 * time.Minute)
	if again := assembledCode(t, e); again != first || loc.calls != 1 {
		t.Errorf("有结果时用同一份：定位调了 %d 次", loc.calls)
	}
}

// 读错误失败：说「没读到」、不说「没有」；2 分钟后读得到了就重新取
func TestIncidentErrors_ReadFailureIsNotReused(t *testing.T) {
	agent := &errorsAgent{fail: true, groups: []apm.ErrorGroupStat{checkoutTimeouts(codeT0.Add(-2 * time.Minute))}}
	e, at := errorRateIncident(t, agent, &codeLocatorFake{views: map[string]*model.ErrorCodeView{errorgroups.Fingerprint(keyCheckoutTimeout): locatedView()}})
	if got := assembledCode(t, e).render(time.UTC); !strings.Contains(got, "没读到") || strings.Contains(got, "没有挂在它上面的错误") {
		t.Fatalf("读失败：\n%s", got)
	}
	agent.fail = false
	*at = at.Add(2 * time.Minute)
	if got := assembledCode(t, e).render(time.UTC); !strings.Contains(got, "服务 shop/checkout 的一种错误") {
		t.Errorf("读得到之后重新取：\n%s", got)
	}
}

func freshErrors(t *testing.T, agent *errorsAgent) *errorgroups.Service {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return errorgroups.NewErrorGroupService(db.ErrorGroups, agent, nil, nil, nil)
}
