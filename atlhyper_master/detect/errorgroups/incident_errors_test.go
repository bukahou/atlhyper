package errorgroups

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 一起 checkout 的事件：03:00 开始，看 02:45 到 03:20
var (
	incStart = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	incFrom  = incStart.Add(-15 * time.Minute)
	incTo    = incStart.Add(20 * time.Minute)
)

type incidentErrorsCase struct {
	t        *testing.T
	groups   []apm.ErrorGroupStat
	baseline map[apm.ErrorGroupKey]int64
	snap     *cluster.ClusterSnapshot
	repo     database.ErrorGroupRepository
	result   apm.ErrorGroupsResult
	agent    *fakeAgent
}

func newIncidentErrorsCase(t *testing.T, groups ...apm.ErrorGroupStat) *incidentErrorsCase {
	return &incidentErrorsCase{t: t, groups: groups, baseline: map[apm.ErrorGroupKey]int64{}, repo: openRepo(t)}
}

// seenBefore 库里早就记着的一种（第一次在 days 天前），过去同一时段一共 baseline 次；另有一回记着 incidentID（空串 = 没记）
func (c *incidentErrorsCase) seenBefore(k apm.ErrorGroupKey, days int, baseline int64, incidentID string) {
	c.t.Helper()
	ctx := context.Background()
	at := incFrom.Add(-time.Duration(days) * 24 * time.Hour)
	g := &apm.ErrorGroupStat{ErrorGroupKey: k, Count: 1, FirstAt: at, LastAt: incFrom.Add(-time.Hour)}
	if err := c.repo.UpsertGroup(ctx, groupRow("c1", apm.ErrorGroupScheme, g)); err != nil {
		c.t.Fatal(err)
	}
	if err := c.repo.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: Fingerprint(k), StartedAt: at, Count: 1, IncidentID: incidentID}); err != nil {
		c.t.Fatal(err)
	}
	if baseline > 0 {
		c.baseline[k] = baseline
	}
}

func (c *incidentErrorsCase) ask(q IncidentErrorsQuery) *IncidentErrors {
	c.t.Helper()
	c.agent = &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		r := c.result
		r.Groups, r.ServiceRequests = c.groups, map[string]int64{}
		for k, n := range c.baseline {
			r.Baseline = append(r.Baseline, apm.ErrorGroupBaseline{ErrorGroupKey: k, Count: n})
		}
		return r
	}}
	s := NewErrorGroupService(c.repo, c.agent, fakeAgents{}, fakeIncidents{}, fakeSnaps{snap: c.snap})
	s.now = func() time.Time { return incTo }
	q.ClusterID, q.IncidentID = "c1", "inc-1"
	if q.Subject == "" {
		q.Subject = "shop/service/checkout"
	}
	q.From, q.To = incFrom, incTo
	got, err := s.ErrorsOfIncident(context.Background(), q)
	if err != nil {
		c.t.Fatal(err)
	}
	return got
}

func (c *incidentErrorsCase) expect(what string, q IncidentErrorsQuery, want ...apm.ErrorGroupKey) {
	c.t.Helper()
	got := c.ask(q)
	ok := len(got.Items) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = got.Items[i].Fingerprint == Fingerprint(want[i])
	}
	if !ok {
		names := []string{}
		for _, it := range got.Items {
			names = append(names, it.Service+"@"+it.Environment+" "+it.Type+" "+it.Operation)
		}
		c.t.Errorf("%s：%v", what, names)
	}
}

func signalOn(entity, metric string) []aiops.MemberSignal {
	return []aiops.MemberSignal{{EntityKey: entity, Metric: metric, FirstSeen: incStart, LastSeen: incStart.Add(5 * time.Minute)}}
}

var (
	highErrors  = signalOn("shop/service/checkout", aiops.MetricAPMHighErrorRate)
	highLatency = signalOn("shop/service/checkout", aiops.MetricAPMHighP99Latency)
	keyPanic    = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "PanicError", Operation: "POST /pay"}
	key404      = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Operation: "GET cart.shop.svc/items", Peer: "cart.shop.svc", Class: apm.ErrorClassClient}
)

// 事件刚建立、回合还没记（库是空的）：错误率异常的服务上新出现的错误直接认得出；别的服务的不算
func TestErrorsOfIncident_WithoutRecordedEpisode(t *testing.T) {
	c := newIncidentErrorsCase(t, stat(keyTimeout, 40, incStart.Add(-2*time.Minute)), stat(keyOld, 90, incStart))
	c.expect("错误率异常的服务", IncidentErrorsQuery{Signals: highErrors}, keyTimeout)
	// 按同样的参数问 Agent：与错误页的列表同一条查询（不按服务筛）
	if p := c.agent.calls[0]; len(c.agent.calls) != 1 || p.Service != "" || !p.Series || p.BaselineDays != model.ErrorBaselineDays {
		t.Errorf("只问一次、与列表同一条查询：%+v", c.agent.calls)
	}
}

// 按时延开的事件，同服务零星出现的老错误不挂（这一次比过去同一时段多，状态会是「变多」也不挂）；
// 对照：同一份数据，错误率异常时挂；按时延开、但以前从没出现过的错误挂
func TestErrorsOfIncident_LatencyIgnoresSporadicOldErrors(t *testing.T) {
	c := newIncidentErrorsCase(t, stat(keyTimeout, 1, incStart))
	c.seenBefore(keyTimeout, 5, 1, "")
	c.expect("零星老错误", IncidentErrorsQuery{Signals: highLatency})
	c.expect("资源、K8s 状态开的（没有链路信号）", IncidentErrorsQuery{Signals: signalOn("shop/pod/checkout-1", "container_anomaly")})
	c.expect("对照，错误率异常", IncidentErrorsQuery{Signals: highErrors}, keyTimeout)

	fresh := newIncidentErrorsCase(t, stat(keyPanic, 3, incStart), stat(keyTimeout, 1, incStart))
	fresh.seenBefore(keyTimeout, 5, 1, "")
	fresh.expect("按时延开、以前没出现过的", IncidentErrorsQuery{Signals: highLatency}, keyPanic)
}

// 错误率异常的服务：变多的、过去没有可比的挂；平常就这么多的不挂；只有平常那几种时就是那几种；已知而没变多的算平常
func TestErrorsOfIncident_UsualErrors(t *testing.T) {
	c := newIncidentErrorsCase(t, stat(keyTimeout, 50, incStart), stat(keyPanic, 60, incStart))
	c.seenBefore(keyTimeout, 7, 7, "") // 平均每天 1 次 → 50 次
	c.seenBefore(keyPanic, 7, 7*60, "")
	c.expect("变多的挂、平常的不挂", IncidentErrorsQuery{Signals: highErrors}, keyTimeout)

	only := newIncidentErrorsCase(t, stat(keyPanic, 60, incStart))
	only.seenBefore(keyPanic, 7, 7*60, "")
	only.expect("只有平常那一种", IncidentErrorsQuery{Signals: highErrors}, keyPanic)

	// 昨天零星出过、过去同一时段一次都没有：没有可比的，不当成平常
	unseen := newIncidentErrorsCase(t, stat(keyTimeout, 500, incStart), stat(keyPanic, 3, incStart))
	unseen.seenBefore(keyTimeout, 2, 0, "")
	unseen.expect("过去同一时段没有可比的", IncidentErrorsQuery{Signals: highErrors}, keyTimeout, keyPanic)

	known := newIncidentErrorsCase(t, stat(keyTimeout, 500, incStart), stat(keyPanic, 3, incStart))
	known.seenBefore(keyTimeout, 2, 0, "")
	if ok, err := known.repo.SetKnown(context.Background(), "c1", Fingerprint(keyTimeout), "u1", incFrom.Add(-time.Hour)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	known.expect("标了已知、没有变多", IncidentErrorsQuery{Signals: highErrors}, keyPanic)
}

// 告警条件盯着的那一种在最前（次数更少、是调用方的问题也一样）；调用方的问题不按服务挂；上一轮的错误率信号不算这一轮的
func TestErrorsOfIncident_WatchedFirst(t *testing.T) {
	c := newIncidentErrorsCase(t, stat(keyTimeout, 40, incStart), stat(key404, 2, incStart))
	c.expect("条件盯的在最前", IncidentErrorsQuery{Signals: highErrors, Watched: Fingerprint(key404)}, key404, keyTimeout)
	c.expect("对照，没有条件", IncidentErrorsQuery{Signals: highErrors}, keyTimeout)
	c.expect("条件盯着错误率", IncidentErrorsQuery{Signals: signalOn("shop/service/checkout", aiops.MetricConditionErrorRate)}, keyTimeout)
	if _, ok := model.ConditionMetricOf(aiops.MetricConditionErrorRate); !ok {
		t.Error("告警条件的指标键与允许名单对不上")
	}

	old := newIncidentErrorsCase(t, stat(keyTimeout, 1, incStart))
	old.seenBefore(keyTimeout, 5, 1, "")
	last := []aiops.MemberSignal{{EntityKey: "shop/service/checkout", Metric: aiops.MetricAPMHighErrorRate, FirstSeen: incStart.Add(-3 * time.Hour), LastSeen: incStart.Add(-2 * time.Hour)}}
	old.expect("上一轮的错误率信号", IncidentErrorsQuery{Signals: last})
}

// 回合上记着这起事件编号的照旧算（那一回早已结束也算），排在按服务认下来的后面；记着别的事件的不妨碍按服务认
func TestErrorsOfIncident_RecordedEpisodes(t *testing.T) {
	c := newIncidentErrorsCase(t, stat(keyTimeout, 40, incStart), stat(keyOld, 900, incStart))
	c.seenBefore(keyOld, 5, 5*900, "inc-1")
	c.seenBefore(keyTimeout, 2, 0, "inc-0")
	c.expect("记着这起的在后、记着上一起的照样认", IncidentErrorsQuery{Signals: highErrors}, keyTimeout, keyOld)
	if _, err := c.repo.CloseQuietEpisodes(context.Background(), "c1", incTo.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c.expect("那一回结束以后", IncidentErrorsQuery{Signals: highErrors}, keyTimeout, keyOld)
}

// 同名服务另一个环境的错误不挂：成员带环境时按成员；主体是工作负载时，按这个环境的服务落在哪个工作负载
func TestErrorsOfIncident_OtherEnvironment(t *testing.T) {
	prod, staging := keyTimeout, keyTimeout
	prod.Environment, staging.Environment = "production", "staging"
	c := newIncidentErrorsCase(t, stat(prod, 5, incStart), stat(staging, 50, incStart))
	key := aiops.ServiceKey("shop", "checkout", "production")
	c.expect("成员带环境", IncidentErrorsQuery{Subject: "shop/deployment/checkout", Members: []string{key}, Signals: signalOn(key, aiops.MetricAPMHighErrorRate)}, prod)

	c.snap = &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}}, {Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout-staging"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop", Environment: "production", Workload: "checkout"},
			{Name: "checkout", Namespace: "shop", Environment: "staging", Workload: "checkout-staging"},
		}},
	}
	c.expect("只有工作负载", IncidentErrorsQuery{Subject: "shop/deployment/checkout", Signals: signalOn("shop/deployment/checkout", aiops.MetricAPMHighErrorRate)}, prod)
}

// 链路里的服务名与 K8s 名字不同：主体是它的工作负载，或成员是名字不同的 K8s Service，都对得上；对照：没有落点时不猜
func TestErrorsOfIncident_K8sNameDiffers(t *testing.T) {
	api := apm.ErrorGroupKey{Service: "checkout-api", Namespace: "shop", ErrorType: "TimeoutError", Operation: "POST /checkout"}
	c := newIncidentErrorsCase(t, stat(api, 40, incStart))
	c.expect("没有落点时不猜", IncidentErrorsQuery{Signals: highErrors})
	c.snap = &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}}},
		OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout-api", Namespace: "shop", Workload: "checkout"}}},
	}
	c.expect("成员是 K8s Service", IncidentErrorsQuery{Subject: "shop/deployment/checkout", Members: []string{"shop/service/checkout"}, Signals: highErrors}, api)
	c.expect("只看这一环", IncidentErrorsQuery{Subject: "shop/deployment/checkout", Signals: highErrors, Service: "shop/service/checkout"}, api)
	c.expect("只看别的一环", IncidentErrorsQuery{Subject: "shop/deployment/checkout", Signals: highErrors, Service: "shop/service/catalog"})
}

// 种类太多没取全时标出来；Agent 查询失败时报错，不当成没有
func TestErrorsOfIncident_IncompleteAndFailed(t *testing.T) {
	c := newIncidentErrorsCase(t)
	c.result.Truncated = true
	if got := c.ask(IncidentErrorsQuery{Signals: highErrors}); !got.Truncated || len(got.Items) != 0 {
		t.Errorf("没取全：%+v", got)
	}
	s := NewErrorGroupService(c.repo, &fakeAgent{fail: true}, fakeAgents{}, fakeIncidents{}, nil)
	if got, err := s.ErrorsOfIncident(context.Background(), IncidentErrorsQuery{ClusterID: "c1", IncidentID: "inc-1", From: incFrom, To: incTo}); err == nil {
		t.Errorf("查询失败要报错：%+v", got)
	}
}

// 事件页谁都能点开：不带内容级字段（样例的报错原文、被调的路径、对端）；对照：样例里确实有
func TestErrorsOfIncident_NoContent(t *testing.T) {
	call := stat(apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Operation: "GET cart.shop.svc/items/42", Peer: "cart.shop.svc"}, 5, incStart)
	call.Samples = []apm.ErrorSample{{TraceID: "t1", SpanID: "s1", Message: "cart 42 not reachable", Timestamp: incStart}}
	c := newIncidentErrorsCase(t, call)
	got := c.ask(IncidentErrorsQuery{Signals: highErrors})
	if len(got.Items) != 1 {
		t.Fatalf("对照：认出这一种：%+v", got.Items)
	}
	raw, err := json.Marshal(got.Items)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"not reachable", "/items/42", "cart.shop.svc"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("带出了内容 %q：%s", s, raw)
		}
	}
}

// 被连带的服务（不是主体与成员）：它调主体失败的那一种直接认得出，不等每分钟的合并；它自己别的错误、调别的服务失败、
// 调用方的问题（4xx）不算；对照：不是问被连带对象时照旧不算
func TestErrorsOfIncident_AffectedCaller(t *testing.T) {
	other := apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Operation: "GET catalog.shop.svc.cluster.local/items", Peer: "catalog.shop.svc.cluster.local"}
	c := newIncidentErrorsCase(t, stat(keyGatewayCall, 27, incStart), stat(keyGatewayServer, 40, incStart), stat(other, 9, incStart), stat(keyGateway404, 6, incStart))
	c.snap = peerSnap()
	c.snap.Services = append(c.snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "catalog"}})
	c.expect("被连带的 gateway", IncidentErrorsQuery{Signals: highErrors, Service: "shop/service/gateway", Affected: true}, keyGatewayCall)
	c.expect("对照：没说是被连带的", IncidentErrorsQuery{Signals: highErrors, Service: "shop/service/gateway"})
	c.expect("对照：整起事件（规则不变）", IncidentErrorsQuery{Signals: highErrors})
}
