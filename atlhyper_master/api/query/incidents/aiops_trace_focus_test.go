package incidents

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var focusNow = time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)

// focusQuery 一起进行中的事件：主体是工作负载 checkout，服务 checkout 有 metrics 这几项异常信号
func focusQuery(metrics ...string) *AIOpsQuery {
	svc := aiops.IncidentMember{EntityKey: "shop/service/checkout", EntityType: "service", Namespace: "shop", Name: "checkout"}
	engine := &signalEngine{chainEngine: chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/deployment/checkout", StartedAt: focusNow.Add(-10 * time.Minute), RootCause: svc.EntityKey},
		Members:  []aiops.IncidentMember{svc},
	}}}
	for _, m := range metrics {
		engine.signals = append(engine.signals, aiops.MemberSignal{EntityKey: svc.EntityKey, Metric: m, FirstSeen: focusNow.Add(-10 * time.Minute), LastSeen: focusNow})
	}
	return NewAIOpsQuery(nil, engine, nil, nil)
}

func focusOf(t *testing.T, q *AIOpsQuery) *model.LaneEvidence {
	t.Helper()
	ev, err := q.GetLaneEvidence(context.Background(), "inc-1", "shop/service/checkout", focusNow, model.EvidenceAccess{})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// 错误率异常的服务不画最慢的（成功的）请求；对照：时延异常的照旧画最慢的请求
func TestTraceFocus_ErrorRateIsNotLatency(t *testing.T) {
	if ev := focusOf(t, focusQuery(aiops.MetricAPMHighErrorRate)); ev.TraceFocus == model.TraceFocusLatency {
		t.Errorf("错误率异常却画最慢的请求：%q", ev.TraceFocus)
	}
	if ev := focusOf(t, focusQuery(aiops.MetricAPMHighP99Latency)); ev.TraceFocus != model.TraceFocusLatency {
		t.Errorf("对照，时延异常：%q", ev.TraceFocus)
	}
}

// attachedErrors 假的「这起事件挂着哪几种错误」：记下怎么问的
type attachedErrors struct {
	got   *errorgroups.IncidentErrors
	err   error
	asked []errorgroups.IncidentErrorsQuery
	wait  time.Duration // 问的时候离超时还有多久
}

func (a *attachedErrors) ErrorsOfIncident(ctx context.Context, q errorgroups.IncidentErrorsQuery) (*errorgroups.IncidentErrors, error) {
	a.asked = append(a.asked, q)
	if at, ok := ctx.Deadline(); ok {
		a.wait = time.Until(at)
	}
	return a.got, a.err
}

func kinds(fps ...string) *errorgroups.IncidentErrors {
	out := &errorgroups.IncidentErrors{Items: []model.ErrorGroupItem{}}
	for _, fp := range fps {
		out.Items = append(out.Items, model.ErrorGroupItem{Fingerprint: fp, Service: "checkout", Namespace: "shop"})
	}
	return out
}

// 错误率异常的一环看什么：认出来的最主要那一种（写明还有几种）；没认出来看失败的请求，「没有」「没读到」「过了保留期」分开；
// 时延也异常时最慢的请求一起给；只有时延异常的不多查一次
func TestTraceFocus_ByErrors(t *testing.T) {
	errorRate, latency := aiops.MetricAPMHighErrorRate, aiops.MetricAPMHighP99Latency
	one, zero := 1, 0
	for _, c := range []struct {
		name    string
		metrics []string
		errs    *attachedErrors
		ended   time.Duration // 事件多久以前结束的；0 = 进行中
		want    model.LaneEvidence
		asked   int
	}{
		{"认出两种", []string{errorRate}, &attachedErrors{got: kinds("fp-a", "fp-b")}, 0, model.LaneEvidence{TraceFocus: "error_group", ErrorGroup: "fp-a", OtherErrorGroups: &one}, 1},
		{"条件盯着错误率", []string{aiops.MetricConditionErrorRate}, &attachedErrors{got: kinds("fp-a")}, 0, model.LaneEvidence{TraceFocus: "error_group", ErrorGroup: "fp-a", OtherErrorGroups: &zero}, 1},
		{"两者都异常", []string{errorRate, latency}, &attachedErrors{got: kinds("fp-a")}, 0, model.LaneEvidence{TraceFocus: "error_group", ErrorGroup: "fp-a", OtherErrorGroups: &zero, SlowRequests: true}, 1},
		{"一种都没有", []string{errorRate}, &attachedErrors{got: kinds()}, 0, model.LaneEvidence{TraceFocus: "failed_requests", ErrorsReason: "none"}, 1},
		{"读失败", []string{errorRate}, &attachedErrors{err: errors.New("agent offline")}, 0, model.LaneEvidence{TraceFocus: "failed_requests", ErrorsReason: "unavailable"}, 1},
		{"超时", []string{errorRate, latency}, &attachedErrors{err: context.DeadlineExceeded}, 0, model.LaneEvidence{TraceFocus: "failed_requests", ErrorsReason: "unavailable", SlowRequests: true}, 1},
		{"没取全、取到的里面没有", []string{errorRate}, &attachedErrors{got: &errorgroups.IncidentErrors{Truncated: true}}, 0, model.LaneEvidence{TraceFocus: "failed_requests", ErrorsReason: "unavailable"}, 1},
		{"过了保留期", []string{errorRate}, &attachedErrors{got: kinds()}, 9 * 24 * time.Hour, model.LaneEvidence{TraceFocus: "failed_requests", ErrorsReason: "beyond_retention"}, 1},
		{"只有时延异常", []string{latency}, &attachedErrors{got: kinds("fp-a")}, 0, model.LaneEvidence{TraceFocus: "latency", SlowRequests: true}, 0},
		{"没有链路信号", []string{"container_anomaly"}, &attachedErrors{got: kinds("fp-a")}, 0, model.LaneEvidence{TraceFocus: "latency", SlowRequests: true}, 0},
	} {
		q := focusQuery(c.metrics...)
		if c.ended > 0 {
			d := q.aiopsEngine.(*signalEngine).detail
			d.State, d.StartedAt, d.DurationS = aiops.StateStable, focusNow.Add(-c.ended), 600
		}
		q.Evidence.Errors = c.errs
		ev := focusOf(t, q)
		others := func(n *int) int {
			if n == nil {
				return -1
			}
			return *n
		}
		if ev.TraceFocus != c.want.TraceFocus || ev.ErrorGroup != c.want.ErrorGroup || others(ev.OtherErrorGroups) != others(c.want.OtherErrorGroups) ||
			ev.ErrorsReason != c.want.ErrorsReason || ev.SlowRequests != c.want.SlowRequests {
			t.Errorf("%s：看 %q %q 还有 %d 种，原因 %q，最慢的请求 %v", c.name, ev.TraceFocus, ev.ErrorGroup, others(ev.OtherErrorGroups), ev.ErrorsReason, ev.SlowRequests)
		}
		if len(c.errs.asked) != c.asked {
			t.Errorf("%s：问了 %d 次错误", c.name, len(c.errs.asked))
		}
		if ev.TracedService == nil || ev.TracedService.Service != "checkout" || ev.TracedService.Namespace != "shop" {
			t.Errorf("%s：链路里的身份 %+v", c.name, ev.TracedService)
		}
		if len(ev.Sections) == 0 && ev.Why == nil && ev.LaneKey == "" {
			t.Errorf("%s：证据的其余部分没给", c.name)
		}
	}
}

// 问的是这起事件、这一环、事件的时间段（开始前 15 分钟到现在），等的时间有上限
func TestTraceFocus_AsksForThisLane(t *testing.T) {
	errs := &attachedErrors{got: kinds("fp-a")}
	q := focusQuery(aiops.MetricAPMHighErrorRate)
	q.Evidence.Errors = errs
	focusOf(t, q)
	got := errs.asked[0]
	if got.ClusterID != "c1" || got.IncidentID != "inc-1" || got.Subject != "shop/deployment/checkout" || got.Service != "shop/service/checkout" ||
		len(got.Members) != 1 || len(got.Signals) != 1 || !got.From.Equal(focusNow.Add(-25*time.Minute)) || !got.To.Equal(focusNow) {
		t.Errorf("怎么问的：%+v", got)
	}
	if errs.wait <= 0 || errs.wait > laneErrorsTimeout {
		t.Errorf("等多久：%v", errs.wait)
	}
}

// 告警条件盯着的那一种：查询失败也照样看它（不知道还有几种）；查到了写还有几种
func TestTraceFocus_WatchedSurvivesReadFailure(t *testing.T) {
	watching := func(errs *attachedErrors) *model.LaneEvidence {
		q := focusQuery("error_group.count")
		d := q.aiopsEngine.(*signalEngine).detail
		d.Source, d.ConditionID = database.IncidentSourceCondition, "cond-1"
		q.Targets = fixedTargets{&model.ConditionTargetView{Kind: model.ConditionTargetErrorGroup, Name: "fp-w",
			ErrorGroup: &model.ConditionTargetError{Fingerprint: "fp-w", Service: "checkout", Namespace: "shop"}}}
		q.Evidence.Errors = errs
		return focusOf(t, q)
	}
	if ev := watching(&attachedErrors{err: errors.New("agent offline")}); ev.TraceFocus != model.TraceFocusErrorGroup || ev.ErrorGroup != "fp-w" || ev.OtherErrorGroups != nil || ev.ErrorsReason != "" {
		t.Errorf("没读到：%+v", ev)
	}
	errs := &attachedErrors{got: kinds("fp-w", "fp-a")}
	if ev := watching(errs); ev.ErrorGroup != "fp-w" || ev.ErrorsBasis != model.LaneErrorsBasisCondition || ev.OtherErrorGroups == nil || *ev.OtherErrorGroups != 1 || errs.asked[0].Watched != "fp-w" {
		t.Errorf("读到了：%+v", ev)
	}
}

// 被连带的服务（自己没有信号）按错误率异常看；源头、受影响那一行看它自己那一起事件的
func TestTraceFocus_LinkedLanes(t *testing.T) {
	entity := model.ChainEntity{Key: "shop/service/web", Kind: "service", Namespace: "shop", Name: "web"}
	errs := &attachedErrors{got: kinds("fp-a")}
	q := focusQuery(aiops.MetricAPMHighP99Latency)
	q.Evidence.Errors = errs
	ev := &model.LaneEvidence{}
	q.traceEvidence(context.Background(), ev, "inc-1", &model.ChainLane{Type: "service", Role: model.ChainRoleAffected, Entity: entity, Linked: &model.ChainLinked{}}, nil, focusNow)
	if ev.TraceFocus != model.TraceFocusErrorGroup || errs.asked[0].Service != entity.Key || errs.asked[0].IncidentID != "inc-1" || !errs.asked[0].Affected {
		t.Errorf("被连带的服务：%+v", ev)
	}
	// 一种都没认出来时也不说它的错误率异常
	q.Evidence.Errors = &attachedErrors{got: kinds()}
	ev = &model.LaneEvidence{}
	q.traceEvidence(context.Background(), ev, "inc-1", &model.ChainLane{Type: "service", Role: model.ChainRoleAffected, Entity: entity, Linked: &model.ChainLinked{}}, nil, focusNow)
	if ev.TraceFocus != model.TraceFocusFailedRequests || ev.ErrorsBasis != model.LaneErrorsBasisAffected || ev.ErrorsReason != model.LaneErrorsNone {
		t.Errorf("被连带的服务、一种都没认出来：%+v", ev)
	}
	// 对照：自己有错误率信号的一行
	q = focusQuery(aiops.MetricAPMHighErrorRate)
	own := &attachedErrors{got: kinds()}
	q.Evidence.Errors = own
	if ev := focusOf(t, q); ev.ErrorsBasis != model.LaneErrorsBasisErrorRate || ev.ErrorsReason != model.LaneErrorsNone || own.asked[0].Affected {
		t.Errorf("自己的错误率异常：%+v", ev)
	}
	// 对照：时延异常的一行不看错误
	if ev := focusOf(t, focusQuery(aiops.MetricAPMHighP99Latency)); ev.ErrorsBasis != "" {
		t.Errorf("时延异常：%+v", ev)
	}
	entity.Key = "shop/service/checkout"
	q = focusQuery(aiops.MetricAPMHighErrorRate)
	q.Evidence.Errors = errs
	q.traceEvidence(context.Background(), &model.LaneEvidence{}, "inc-1", &model.ChainLane{Type: "service", Entity: entity, Linked: &model.ChainLinked{IncidentID: "inc-2"}}, nil, focusNow)
	if errs.asked[len(errs.asked)-1].IncidentID != "inc-2" {
		t.Errorf("那一起自己的事件：%+v", errs.asked[len(errs.asked)-1])
	}
}

// 说得出是哪个接口变慢时，最慢的请求只看那个接口的；不是出事的那个服务、不是变慢的、说不出接口的都不分接口
func TestTraceFocus_SlowOperation(t *testing.T) {
	login := &aiops.WorseOperation{Name: "POST /login", Now: 700}
	for _, c := range []struct {
		name string
		what *aiops.IncidentWhat
		root string
		want string
	}{
		{"登录接口变慢", &aiops.IncidentWhat{Kind: aiops.WhatSlow, Operation: login}, "shop/service/checkout", "POST /login"},
		{"变慢的是别的服务", &aiops.IncidentWhat{Kind: aiops.WhatSlow, Operation: login}, "shop/service/orders", ""},
		{"报错的接口", &aiops.IncidentWhat{Kind: aiops.WhatFailing, Operation: login}, "shop/service/checkout", ""},
		{"说不出接口", &aiops.IncidentWhat{Kind: aiops.WhatSlow}, "shop/service/checkout", ""},
		{"没存下出了什么事", nil, "shop/service/checkout", ""},
	} {
		q := focusQuery(aiops.MetricAPMHighP99Latency)
		d := q.aiopsEngine.(*signalEngine).detail
		d.What, d.RootCause = c.what, c.root
		if ev := focusOf(t, q); ev.SlowOperation != c.want {
			t.Errorf("%s：看的接口 %q，应为 %q", c.name, ev.SlowOperation, c.want)
		}
	}
}
