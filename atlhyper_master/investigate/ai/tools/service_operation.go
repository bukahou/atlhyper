package tools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// releaseLatest query_service 的 release：最近的一次发布
const releaseLatest = "latest"

const (
	// releaseLookback 往前找多久的发布（链路只留这么久，再早的没有数可比）
	releaseLookback = absoluteRetention
	// maxComparedOperations 不指定接口时最多比几个（两边请求合起来多的在前）
	maxComparedOperations = 8
	// maxKnownOperations 没有这个接口时列几个有请求的接口给它认
	maxKnownOperations = 15
)

// operationDescription query_service 说明里按接口看、按发布比的那几句
var operationDescription = fmt.Sprintf("给 operation 只看一个接口在那段时间的次数、出错几次、P50 / P95 / P99（同样带 earlierDays；要对到是哪一刻变慢的，换几段时间各查一次）；"+
	"给 release（latest 或那次发布的时刻）看发布前后：service 是整个服务前后各 %d 分钟、判没判成变坏（与服务页「发布前后」同一份），"+
	"operations 是同一个接口前后各多少次、P95 多少（指定了接口而一边不到 %d 个请求时放宽到前后各 %d 小时，不越过相邻的发布）。样本太少的写在 note 里，不下结论。",
	int(releasecompare.Side/time.Minute), releasecompare.VerdictMinRequests, int(releasecompare.WideSide/time.Hour))

// ReleaseReader 一次发布前后的服务与接口统计（releasecompare.Comparer 满足）；没有这次发布时返回 nil
type ReleaseReader interface {
	ReleaseAt(ctx context.Context, clusterID, namespace, name string, env *string, at time.Time, operation string, lookback time.Duration) (*releasecompare.ReleaseOperations, error)
}

// operationNumbers 一个接口在一段时间里的数
type operationNumbers struct {
	Environment string  `json:"environment,omitempty"`
	Name        string  `json:"name,omitempty"`
	Requests    int64   `json:"requests"`
	Errors      int64   `json:"errors"`
	Received    int64   `json:"received,omitempty"` // 只送来一部分链路时真正收到几个：requests、errors 是按比例估计的
	ErrorPct    float64 `json:"errorPct"`
	AvgMs       float64 `json:"avgMs"`
	P50Ms       float64 `json:"p50Ms"`
	P95Ms       float64 `json:"p95Ms"`
	P99Ms       float64 `json:"p99Ms"`
}

func numbersOf(o apm.OperationStats) operationNumbers {
	out := operationNumbers{Environment: o.Environment, Name: o.OperationName, Requests: o.EstimatedRequests(), Errors: o.EstimatedErrors(), ErrorPct: math.Round((1-o.SuccessRate)*10000) / 100,
		AvgMs: o.AvgDurationMs, P50Ms: o.P50Ms, P95Ms: o.P95Ms, P99Ms: o.P99Ms}
	if out.Requests != o.SpanCount {
		out.Received = o.SpanCount
	}
	return out
}

// fewRequestsNote 收到的请求太少时附的一句（与判服务的延迟、错误率同一个门槛）；够了为空串。n 是真正收到的个数
func fewRequestsNote(where string, n int64) string {
	if n >= aiops.MinServiceRequests {
		return ""
	}
	return fmt.Sprintf("%s只收到 %d 个请求（不到 %d 个）：P95 差不多就是最慢的那一两个，只给数，不下结论", where, n, aiops.MinServiceRequests)
}

// queryOperation 一个服务的一个接口在一段时间里的统计（与服务页的接口表同一条查询）
func queryOperation(ctx context.Context, d Deps, clusterID string, p queryServiceParams, now time.Time) (string, error) {
	w, ttl, text, err := serviceWindowOf(p, now)
	if err != nil {
		return "", err
	}
	if w == nil {
		w, ttl = &command.TimeWindow{Since: fmt.Sprintf("%dm", int(apm.SnapshotWindow/time.Minute))}, apmwindow.CacheTTL(int(apm.SnapshotWindow/time.Minute))
	}
	if d.Commands == nil {
		return "", errNotWired("指令通道")
	}
	if hiddenOf(ctx).HasNamespace(p.Namespace) {
		return "", fmt.Errorf("%w：%s里链路中没有服务 %s/%s", toolkit.ErrInvalidParams, text, p.Namespace, p.Name)
	}
	win, err := apmwindow.Fetch(ctx, aiQuerier{d: d}, clusterID, *w, ttl, apmwindow.Parts{Operations: true})
	if err != nil {
		return "", fmt.Errorf("按时间窗查接口统计失败: %w", err)
	}
	ns, name := tracedNameFor(d, clusterID, p.Namespace, p.Name)
	all := apm.OperationsOf(win.Operations, name, apm.ServiceScope{Namespace: ns, Env: envFilter(p.Environment)})
	slices.SortStableFunc(all, func(a, b apm.OperationStats) int { return cmp.Compare(b.SpanCount, a.SpanCount) })
	out := map[string]any{"window": text, "namespace": ns, "name": name}
	rows := []operationNumbers{}
	var requests int64
	for _, o := range all {
		if o.OperationName == p.Operation {
			rows = append(rows, numbersOf(o))
			requests += o.SpanCount
		}
	}
	if len(rows) == 0 {
		known := []string{}
		for _, o := range all[:min(len(all), maxKnownOperations)] {
			known = append(known, fmt.Sprintf("%s（%d 次）", o.OperationName, o.EstimatedRequests()))
		}
		out["note"], out["knownOperations"] = "这段时间没有接口 "+p.Operation+" 的请求；knownOperations 是这个服务有请求的接口（为空 = 这个服务这段时间一个请求也没有）", known
		return marshal(out)
	}
	out["operation"] = rows
	if len(rows) == 1 {
		if err := addEarlierDays(ctx, out, w, now, rows[0].P95Ms, d.operationHours(clusterID, ns, name, rows[0].Environment, p.Operation)); err != nil {
			return "", err
		}
	}
	if note := fewRequestsNote("这段时间", requests); note != "" {
		out["note"] = note
	}
	return marshal(out)
}

// operationChange 同一个接口在发布前后的数；一边没有请求为 null
type operationChange struct {
	Name        string            `json:"name"`
	Environment string            `json:"environment,omitempty"`
	Before      *operationNumbers `json:"before"`
	After       *operationNumbers `json:"after"`
}

// queryRelease 一次发布前后：服务级与服务页「发布前后」同一份，接口级逐个对比
func queryRelease(ctx context.Context, d Deps, clusterID string, p queryServiceParams) (string, error) {
	if d.Releases == nil {
		return "", errNotWired("发布前后对比")
	}
	var at time.Time
	if p.Release != releaseLatest {
		var err error
		if at, err = time.Parse(time.RFC3339, p.Release); err != nil {
			return "", fmt.Errorf("%w：release 写 latest，或那次发布的时刻（带时区偏移的 RFC 3339），收到 %q", toolkit.ErrInvalidParams, p.Release)
		}
	}
	ns, name := tracedNameFor(d, clusterID, p.Namespace, p.Name)
	missing := fmt.Errorf("%w：最近 %s里没有找到服务 %s/%s 的这次发布（认不出它的工作负载时也是这样）", toolkit.ErrNotFound, spanText(releaseLookback), p.Namespace, p.Name)
	if hiddenOf(ctx).HasNamespace(p.Namespace) {
		return "", missing
	}
	got, err := d.Releases.ReleaseAt(ctx, clusterID, ns, name, envFilter(p.Environment), at, p.Operation, releaseLookback)
	if errors.Is(err, releasecompare.ErrNoSnapshot) {
		return "", fmt.Errorf("%w：%s", ErrNoClusterData, clusterID)
	}
	if err != nil {
		return "", fmt.Errorf("查发布前后失败: %w", err)
	}
	if got == nil {
		return "", missing
	}
	title, details := changes.Describe(got.Release.Change)
	span := func(w releasecompare.OperationsWindow) map[string]string {
		return map[string]string{"from": w.From.UTC().Format(time.RFC3339), "to": w.To.UTC().Format(time.RFC3339)}
	}
	list, more, notes := compareOperations(got, p.Operation)
	out := map[string]any{"namespace": ns, "name": name, "release": map[string]any{"at": got.Release.At, "what": strings.Join(append([]string{title}, details...), "；")},
		"service": got.Release.Compare, "operations": list, "operationsWindow": map[string]any{"before": span(got.Before), "after": span(got.After)}}
	if more > 0 {
		out["operationsNotListed"] = more
	}
	if c := got.Release.Compare; c != nil && c.Status == model.ReleaseCompareFailed {
		notes = append(notes, "整个服务的前后对比这一次没查到，不能据此说没有变化")
	}
	if len(notes) > 0 {
		out["note"] = strings.Join(notes, "；")
	}
	return marshal(out)
}

// compareOperations 同名同环境的接口两边对上，两边请求合起来多的在前；指定了接口时写明两边够不够数
func compareOperations(got *releasecompare.ReleaseOperations, operation string) (list []operationChange, more int, notes []string) {
	type key struct{ name, env string }
	at := map[key]int{}
	list = []operationChange{}
	put := func(ops []apm.OperationStats, set func(*operationChange, *operationNumbers)) (n int64) {
		for _, o := range ops {
			k := key{o.OperationName, o.Environment}
			i, ok := at[k]
			if !ok {
				i = len(list)
				at[k] = i
				list = append(list, operationChange{Name: o.OperationName, Environment: o.Environment})
			}
			v := numbersOf(o)
			v.Name, v.Environment = "", ""
			set(&list[i], &v)
			n += o.SpanCount
		}
		return n
	}
	before := put(got.Before.Operations, func(c *operationChange, v *operationNumbers) { c.Before = v })
	after := put(got.After.Operations, func(c *operationChange, v *operationNumbers) { c.After = v })
	total := func(c operationChange) (n int64) {
		for _, v := range []*operationNumbers{c.Before, c.After} {
			if v != nil {
				n += v.Requests
			}
		}
		return n
	}
	slices.SortStableFunc(list, func(a, b operationChange) int { return cmp.Compare(total(b), total(a)) })
	if len(list) > maxComparedOperations {
		list, more = list[:maxComparedOperations], len(list)-maxComparedOperations
	}
	if operation == "" {
		return list, more, []string{fmt.Sprintf("请求不到 %d 个的一边，P95 差不多就是最慢的那一两个，不下结论", aiops.MinServiceRequests)}
	}
	if len(list) == 0 {
		return list, more, []string{"发布前后这两段时间都没有这个接口的请求（接口名按服务详情里 operations 的写法）"}
	}
	for _, side := range []struct {
		where string
		n     int64
	}{{"发布前", before}, {"发布后", after}} {
		if note := fewRequestsNote(side.where, side.n); note != "" {
			notes = append(notes, note)
		}
	}
	return list, more, notes
}

// tracedNameFor 给的是 K8s Service 名时换成它在链路里的命名空间与名字；没有快照或对不上时原样
func tracedNameFor(d Deps, clusterID, namespace, name string) (string, string) {
	var snap *cluster.ClusterSnapshot
	if d.Snapshots != nil {
		snap, _ = d.Snapshots.GetSnapshot(clusterID)
	}
	if snap == nil {
		return namespace, name
	}
	id := tracedIdentity(snap, namespace, name)
	return id.Namespace, id.Name
}

// callForModel 一条调用加上最慢的一次（平均与 P95 盖得住偶尔很慢的一次）；没有这个数时不给
type callForModel struct {
	model.ServiceCall
	SlowestMs *float64 `json:"slowestMs,omitempty"`
}

func callsForModel(calls []model.ServiceCall) []callForModel {
	out := make([]callForModel, 0, len(calls))
	for _, c := range calls {
		row := callForModel{ServiceCall: c}
		if c.MaxMs > 0 {
			row.SlowestMs = ptr(c.MaxMs)
		}
		out = append(out, row)
	}
	return out
}
