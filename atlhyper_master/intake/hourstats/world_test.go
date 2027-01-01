package hourstats

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// world 造出来的一个集群：一批段与日志，和按它们回答查询的 Agent
type world struct {
	mu    sync.Mutex
	spans []fakeSpan
	logs  []fakeLog
	// readings / visits 机器与网址的读数（见 history_world_test.go）；都没有时当作只管链路与日志的情形
	readings []fakeReading
	visits   []fakeVisit

	// perHour 整段现查时每扫一小时的数据要多久；按小时的查询同一个价
	perHour time.Duration
	// refuse 按小时的查询回这个失败类别（旧版 Agent、出错）；空 = 照常
	refuse string
	// refuseHistory 只有机器与网址的那两类回这个
	refuseHistory string
	asked         []*model.CreateCommandRequest
	inside        int // 正在做的条数
	most          int
}

type fakeSpan struct {
	at                   time.Time
	service, ns, env, op string
	client               bool
	db, peer             string
	source               *apm.ServiceRef // 跨服务的调用方（被调方的段才有）
	durNs                uint64
	failed               bool
}

type fakeLog struct {
	at                         time.Time
	service, ns, env, severity string
}

func (f fakeSpan) ref() apm.ServiceRef {
	return apm.ServiceRef{Namespace: f.ns, Name: f.service, Environment: f.env}
}

func newWorld(from, to time.Time, perHour int) *world {
	rng := rand.New(rand.NewPCG(7, 9))
	w := &world{}
	gateway := apm.ServiceRef{Namespace: "shop", Name: "gateway"}
	services := []struct {
		apm.ServiceRef
		median float64
		ops    []string
	}{
		{gateway, 40, []string{"GET /", "GET /orders/{id}", "POST /orders"}},
		{apm.ServiceRef{Namespace: "shop", Name: "checkout", Environment: "prod"}, 12, []string{"POST /pay"}},
		{apm.ServiceRef{Namespace: "shop", Name: "checkout", Environment: "dev"}, 80, []string{"POST /pay"}},
		{apm.ServiceRef{Namespace: "jobs", Name: "checkout"}, 900, []string{"run"}},
	}
	for hour := from.Truncate(time.Hour); hour.Before(to); hour = hour.Add(time.Hour) {
		for i := range perHour {
			at := hour.Add(time.Duration(rng.Int64N(int64(time.Hour))))
			if at.Before(from) || !at.Before(to) {
				continue
			}
			sv := services[i%len(services)]
			dur := uint64(sv.median * 1e6 * (0.2 + rng.ExpFloat64()))
			if rng.IntN(500) == 0 {
				dur += 6e9 // 偶尔一个慢请求
			}
			s := fakeSpan{at: at, service: sv.Name, ns: sv.Namespace, env: sv.Environment, op: sv.ops[rng.IntN(len(sv.ops))], durNs: dur, failed: rng.IntN(40) == 0}
			if sv.Name == "checkout" && sv.Namespace == "shop" {
				s.source = &gateway
			}
			w.spans = append(w.spans, s)
			c := fakeSpan{at: at, service: sv.Name, ns: sv.Namespace, env: sv.Environment, client: true, durNs: dur / 3, failed: rng.IntN(60) == 0}
			if i%2 == 0 {
				c.db = "postgresql"
			} else {
				c.peer = "ledger"
			}
			w.spans = append(w.spans, c)
			w.logs = append(w.logs, fakeLog{at, sv.Name, sv.Namespace, sv.Environment, []string{"INFO", "WARN", "ERROR", ""}[rng.IntN(4)]})
		}
	}
	return w
}

func (w *world) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}, {ClusterID: "gone", Status: agentmodel.StatusOffline}}, nil
}

// ExecuteCommandSync 按小时的查询从造的数据里算；其余的只记下、按扫的小时数花时间，回一个认得出是整段现查的结果
func (w *world) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	w.mu.Lock()
	w.asked = append(w.asked, req)
	w.inside++
	w.most = max(w.most, w.inside)
	refuse := w.refuse
	if req.Action == command.ActionQueryMetrics && refuse == "" {
		refuse = w.refuseHistory
	}
	w.mu.Unlock()
	defer func() { w.mu.Lock(); w.inside--; w.mu.Unlock() }()

	var out any = directAnswer
	hours := 0.0
	if req.Params["sub_action"] == "hour_stats" {
		if refuse != "" {
			return &command.Result{Success: false, Code: refuse}, nil
		}
		var p command.HourStatsParams
		if err := command.ParseParams(req.Params, &p); err != nil {
			return nil, err
		}
		for _, r := range p.Ranges {
			if len(p.Parts) > 1 || p.Parts[0] != apm.HourPartCounts {
				hours += r.To.Sub(r.From).Hours()
			}
		}
		w.mu.Lock()
		switch req.Action {
		case command.ActionQueryLogs:
			out = w.logHours(p)
		case command.ActionQueryMetrics:
			out = w.historyHours(p)
		default:
			out = w.traceHours(p)
		}
		w.mu.Unlock()
	} else {
		var tw command.TimeWindow
		_ = command.ParseParams(req.Params, &tw)
		hours = tw.SinceOr(0).Hours()
	}
	select {
	case <-time.After(time.Duration(hours * float64(w.perHour))):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	raw, err := json.Marshal(out)
	return &command.Result{Success: true, Output: string(raw)}, err
}

const directAnswer = "整段现查"

func inRanges(at time.Time, ranges []command.HourRange) bool {
	return slices.ContainsFunc(ranges, func(r command.HourRange) bool { return !at.Before(r.From) && at.Before(r.To) })
}

// statsOf 一组请求的可相加的统计
func statsOf(spans []fakeSpan) apm.RequestStats {
	s := apm.RequestStats{MinNs: ^uint64(0)}
	counts := map[uint16]uint64{}
	for _, f := range spans {
		s.Count++
		if f.failed {
			s.Errors++
		}
		s.SumNs += f.durNs
		s.MinNs, s.MaxNs = min(s.MinNs, f.durNs), max(s.MaxNs, f.durNs)
		counts[apm.LatencyBucketOf(f.durNs)]++
	}
	var buckets []uint16
	for b := range counts {
		buckets = append(buckets, b)
	}
	slices.Sort(buckets)
	ns := make([]uint64, len(buckets))
	for i, b := range buckets {
		ns[i] = counts[b]
	}
	s.Latency, _ = apm.EncodeLatencyCounts(buckets, ns)
	return s
}

func groupSpans[K comparable](spans []fakeSpan, ranges []command.HourRange, key func(fakeSpan) (K, bool)) map[K][]fakeSpan {
	out := map[K][]fakeSpan{}
	for _, f := range spans {
		if inRanges(f.at, ranges) {
			if k, ok := key(f); ok {
				out[k] = append(out[k], f)
			}
		}
	}
	return out
}

func hourOf(at time.Time) int64 { return at.Truncate(time.Hour).Unix() }

func (w *world) traceHours(p command.HourStatsParams) *apm.HourStats {
	out := &apm.HourStats{Scheme: apm.HourStatsScheme}
	if slices.Contains(p.Parts, apm.HourPartCounts) {
		for h, fs := range groupSpans(w.spans, p.Ranges, func(f fakeSpan) (int64, bool) { return hourOf(f.at), true }) {
			out.Counts = append(out.Counts, apm.HourCount{Hour: h, Count: int64(len(fs))})
		}
	}
	type serviceHour struct {
		apm.ServiceRef
		hour int64
	}
	if slices.Contains(p.Parts, apm.HourPartServices) {
		for k, fs := range groupSpans(w.spans, p.Ranges, func(f fakeSpan) (serviceHour, bool) { return serviceHour{f.ref(), hourOf(f.at)}, !f.client }) {
			row := apm.HourService{Hour: k.hour, Name: k.Name, Namespace: k.Namespace, Environment: k.Environment, RequestStats: statsOf(fs), WorkloadRef: "Deployment/" + k.Name}
			for _, f := range fs {
				row.LatestNs = max(row.LatestNs, f.at.UnixNano())
				if f.durNs > apm.HighP99LatencyMs*1e6 {
					row.LatestSlowNs = max(row.LatestSlowNs, f.at.UnixNano())
				}
			}
			out.Services = append(out.Services, row)
		}
	}
	if slices.Contains(p.Parts, apm.HourPartOperations) {
		type opHour struct {
			serviceHour
			op string
		}
		for k, fs := range groupSpans(w.spans, p.Ranges, func(f fakeSpan) (opHour, bool) { return opHour{serviceHour{f.ref(), hourOf(f.at)}, f.op}, !f.client }) {
			out.Operations = append(out.Operations, apm.HourOperation{Hour: k.hour, Service: k.Name, Namespace: k.Namespace, Environment: k.Environment, Operation: k.op, RequestStats: statsOf(fs)})
		}
	}
	if slices.Contains(p.Parts, apm.HourPartCalls) {
		type edgeHour struct {
			from, to apm.ServiceRef
			hour     int64
		}
		for k, fs := range groupSpans(w.spans, p.Ranges, func(f fakeSpan) (edgeHour, bool) {
			if f.source == nil {
				return edgeHour{}, false
			}
			return edgeHour{*f.source, f.ref(), hourOf(f.at)}, true
		}) {
			out.Edges = append(out.Edges, apm.HourEdge{Hour: k.hour, SourceNamespace: k.from.Namespace, Source: k.from.Name, SourceEnvironment: k.from.Environment,
				TargetNamespace: k.to.Namespace, Target: k.to.Name, TargetEnvironment: k.to.Environment, RequestStats: statsOf(fs)})
		}
		type clientHour struct {
			apm.ClientCallKey
			hour int64
		}
		for k, fs := range groupSpans(w.spans, p.Ranges, func(f fakeSpan) (clientHour, bool) {
			return clientHour{apm.ClientCallKey{Service: f.service, Namespace: f.ns, Environment: f.env, DBSystem: f.db, PeerHost: f.peer}, hourOf(f.at)}, f.client
		}) {
			st := statsOf(fs)
			out.Clients = append(out.Clients, apm.HourClientCall{Hour: k.hour, ClientCallKey: k.ClientCallKey, RequestStats: st, ErrorSpans: st.Errors})
		}
	}
	return out
}

func (w *world) logHours(p command.HourStatsParams) *logmodel.HourStats {
	out := &logmodel.HourStats{Scheme: logmodel.HourStatsScheme}
	type key struct {
		hour                       int64
		service, ns, env, severity string
	}
	groups, perHour := map[key]int64{}, map[int64]int64{}
	for _, l := range w.logs {
		if inRanges(l.at, p.Ranges) {
			groups[key{hourOf(l.at), l.service, l.ns, l.env, l.severity}]++
			perHour[hourOf(l.at)]++
		}
	}
	if slices.Contains(p.Parts, logmodel.HourPartCounts) {
		for h, n := range perHour {
			out.Counts = append(out.Counts, logmodel.HourLogCount{Hour: h, Count: n})
		}
	}
	if slices.Contains(p.Parts, logmodel.HourPartLevels) {
		for k, n := range groups {
			out.Levels = append(out.Levels, logmodel.HourLogs{Hour: k.hour, Service: k.service, Namespace: k.ns, Environment: k.env, Severity: k.severity, Count: n})
		}
	}
	return out
}

// take 取走到现在为止问过的
func (w *world) take() []*model.CreateCommandRequest {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.asked
	w.asked = nil
	return out
}

// takeAfter 等记下了 n 条再取走。几份并行地问、一份被拒时，调用方不等其余的就往下走，它们晚一点才记下：
// 直接 take 会漏掉，落进下一次
func (w *world) takeAfter(t testing.TB, n int) []*model.CreateCommandRequest {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		w.mu.Lock()
		asked := len(w.asked)
		w.mu.Unlock()
		if asked >= n {
			return w.take()
		}
		if time.Now().After(deadline) {
			t.Fatalf("等了 5 秒只问了 %d 条，应为 %d", asked, n)
		}
	}
}

func names(reqs []*model.CreateCommandRequest) string {
	var out []string
	for _, r := range reqs {
		out = append(out, command.QueryName(r.Action, r.Params))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// checkQuantile 分位数落在它两边那两个请求的耗时之间（各放宽一格 2.2%）
func checkQuantile(t *testing.T, what string, got float64, spans []fakeSpan, q float64) {
	t.Helper()
	ds := make([]uint64, len(spans))
	for i, f := range spans {
		ds[i] = f.durNs
	}
	slices.Sort(ds)
	i := int(q * float64(len(ds)-1))
	lo, hi := float64(ds[i])/1e6, float64(ds[min(i+1, len(ds)-1)])/1e6
	if got < lo*0.978-0.01 || got > hi*1.022+0.01 {
		t.Errorf("%s：%v，两边的请求是 %v 与 %v", what, got, lo, hi)
	}
}

func fmtRef(r apm.ServiceRef) string {
	return fmt.Sprintf("%s/%s@%s", r.Namespace, r.Name, r.Environment)
}
