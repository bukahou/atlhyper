package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"strconv"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// query_traces 的 breakdown：不列链路，按属性数个数
const (
	breakdownCallers = "callers" // 谁在请求它
	breakdownSlow    = "slow"    // 慢请求与全部请求差在哪（与链路页同一份）
	breakdownFailed  = "failed"  // 失败请求与全部请求差在哪（同上）
)

// maxBreakdownValueRunes 一个取值最多多少个字符（请求里带来的文字）
const maxBreakdownValueRunes = 80

// breakdownDescription 工具说明里按属性数个数的那几句
var breakdownDescription = fmt.Sprintf("\n给 breakdown（同时给 service）不列链路、按属性数个数：callers 看谁在请求它 —— callers 是上一段属于哪个服务（按最近 %d 个带上一段的请求数），"+
	"by 按接口、调用方报的程序名、来源地址、状态码、处理的 Pod 各给次数最多的 %d 个与占全部的百分比、P95 与最慢一次（来源地址认得出是哪个 Pod、节点时写在 is 里；集群外的地址只编号，不给原文）；"+
	"slow / failed 是慢请求（超过 P95）/ 失败请求与全部请求比，哪些取值明显偏多，matched 太少时只当线索。", apm.BreakdownCallerSample, apm.BreakdownTopValues)

type breakdownValue struct {
	Value    string  `json:"value"`
	Is       string  `json:"is,omitempty"` // 来源地址是集群里的谁
	Requests int64   `json:"requests"`
	SharePct float64 `json:"sharePct"`
	Errors   int64   `json:"errors"`
	P95Ms    float64 `json:"p95Ms"`
	MaxMs    float64 `json:"slowestMs"`
}

type breakdownCaller struct {
	Service  string  `json:"service"`
	Requests int64   `json:"requests"`
	SharePct float64 `json:"sharePct"` // 占 callersOf
	Errors   int64   `json:"errors"`
}

type correlationForModel struct {
	Field      string  `json:"field"`
	Value      string  `json:"value"`
	Matched    int64   `json:"matched"`
	MatchedPct float64 `json:"matchedPct"` // 占慢（失败）请求
	AllPct     float64 `json:"allPct"`     // 占全部请求
}

// breakdownRequests 按属性数一个服务（或它的一个接口）收到的请求
func breakdownRequests(ctx context.Context, d Deps, clusterID string, p queryTracesParams, window command.TimeWindow) (string, error) {
	if p.Service == "" {
		return "", fmt.Errorf("%w：breakdown 要同时给 service", toolkit.ErrInvalidParams)
	}
	query := command.QueryTracesParams{SubAction: command.TraceRequestBreakdown, TimeWindow: window, Service: p.Service, Namespace: p.Namespace,
		Env: envFilter(p.Environment), Operation: p.Operation}
	switch p.Breakdown {
	case breakdownSlow:
		query.SubAction, query.Mode = command.TraceCorrelations, apm.CorrelationModeLatency
	case breakdownFailed:
		query.SubAction, query.Mode = command.TraceCorrelations, apm.CorrelationModeFailure
	}
	if err := query.Validate(); err != nil {
		return "", fmt.Errorf("%w: %v", toolkit.ErrInvalidParams, err)
	}
	raw, err := runCommand(ctx, d, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionQueryTraces, Source: command.SourceAI, Params: query.ToParams()})
	if err != nil {
		return "", err
	}
	raw = withoutHidden(ctx, raw)
	who := addressBook(d, clusterID)
	if p.Breakdown != breakdownCallers {
		var res apm.CorrelationResult
		if err := json.Unmarshal([]byte(raw), &res); err != nil {
			return "", fmt.Errorf("解析属性对比: %w", err)
		}
		return marshal(correlationsForModel(p.Breakdown, &res, who))
	}
	var res apm.RequestBreakdown
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		return "", fmt.Errorf("解析请求来源: %w", err)
	}
	return marshal(callersForModel(&res, who))
}

func callersForModel(res *apm.RequestBreakdown, who *addresses) map[string]any {
	out := map[string]any{"requests": res.Requests, "errors": res.Errors}
	if res.Requests == 0 {
		out["note"] = "这段时间没有收到请求（或服务名、环境不对），不是没有人用"
		return out
	}
	callers := make([]breakdownCaller, 0, len(res.Callers))
	for _, c := range res.Callers {
		name := c.Namespace + "/" + c.Name
		if c.Name == "" {
			name = "有上一段，但它不在链路数据里"
		}
		callers = append(callers, breakdownCaller{Service: name, Requests: c.Requests, SharePct: sharePct(c.Requests, res.CallersOf), Errors: c.Errors})
	}
	by := map[string][]breakdownValue{}
	for _, f := range res.Fields {
		values := make([]breakdownValue, 0, len(f.Values))
		for _, v := range f.Values {
			value, is := v.Value, ""
			if f.Field == apm.AttrClientAddress.Name {
				value, is = who.describe(v.Value)
			}
			if v.Value == "" {
				value = "（请求上没有）"
			}
			values = append(values, breakdownValue{Value: truncate.Runes(value, maxBreakdownValueRunes, "…"), Is: is, Requests: v.Requests, SharePct: sharePct(v.Requests, res.Requests),
				Errors: v.Errors, P95Ms: v.P95Ms, MaxMs: v.MaxMs})
		}
		by[f.Field] = values
	}
	out["callers"], out["callersOf"], out["by"] = callers, res.CallersOf, by
	out["noParentPct"] = sharePct(res.NoParent, res.Requests)
	out["note"] = "noParentPct 是没有上一段的占比：从集群外直接来的，或调用方没有接链路，看 user_agent 与 client.address 认是谁"
	return out
}

func correlationsForModel(mode string, res *apm.CorrelationResult, who *addresses) map[string]any {
	kind := "失败"
	if mode == breakdownSlow {
		kind = "慢"
	}
	out := map[string]any{"requests": res.BackgroundCount, "matched": res.ForegroundCount}
	if res.ThresholdMs > 0 {
		out["slowOverMs"] = res.ThresholdMs
	}
	items := make([]correlationForModel, 0, len(res.Items))
	for _, it := range res.Items {
		value, is := it.Value, ""
		switch it.Field {
		case apm.AttrClientAddress.Name:
			if value, is = who.describe(it.Value); is != "" {
				value = is
			}
		case apm.AttrURLPath.Name:
			value = apm.FoldPath(it.Value)
		}
		items = append(items, correlationForModel{Field: it.Field, Value: truncate.Runes(value, maxBreakdownValueRunes, "…"), Matched: it.FgCount,
			MatchedPct: percentOf(it.FgRatio), AllPct: percentOf(it.BgRatio)})
	}
	out["differences"] = items
	switch {
	case res.BackgroundCount == 0:
		out["note"] = "这段时间没有请求（或服务名、环境不对）"
	case res.ForegroundCount == 0:
		out["note"] = "这段时间没有" + kind + "的请求"
	case res.LowSample:
		out["note"] = fmt.Sprintf("%s的只有 %d 个，太少：只当线索，不能下结论", kind, res.ForegroundCount)
	case len(items) == 0:
		out["note"] = "没有哪个取值在" + kind + "的请求里明显偏多"
	}
	return out
}

func sharePct(n, of int64) float64 {
	if of <= 0 {
		return 0
	}
	return math.Round(float64(n)/float64(of)*1000) / 10
}

func percentOf(ratio float64) float64 { return math.Round(ratio*1000) / 10 }

// addresses 来源地址是集群里的谁；集群外的按出现的先后编号（访问者的地址不交给模型）
type addresses struct {
	inside  map[netip.Addr]string
	outside map[string]string
}

func addressBook(d Deps, clusterID string) *addresses {
	a := &addresses{inside: map[netip.Addr]string{}, outside: map[string]string{}}
	if d.Snapshots == nil {
		return a
	}
	if snap, err := d.Snapshots.GetSnapshot(clusterID); err == nil && snap != nil {
		a.learn(snap)
	}
	return a
}

func (a *addresses) learn(snap *cluster.ClusterSnapshot) {
	put := func(ip, who string) {
		if addr, err := netip.ParseAddr(ip); err == nil {
			a.inside[addr] = who
		}
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		for _, ip := range append([]string{p.Status.PodIP}, p.Status.PodIPs...) {
			if ip != p.Status.HostIP { // 用主机网络的 Pod 与节点同一个地址，分不出是谁
				put(ip, "Pod "+p.Summary.Namespace+"/"+p.Summary.Name)
			}
		}
	}
	for i := range snap.Nodes {
		put(snap.Nodes[i].Addresses.InternalIP, "节点 "+snap.Nodes[i].Summary.Name+"（或它上面用主机网络的 Pod）")
	}
}

// describe 地址写给模型的样子与它是谁
func (a *addresses) describe(raw string) (value, is string) {
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		if ap, perr := netip.ParseAddrPort(raw); perr == nil {
			addr = ap.Addr()
		} else {
			return raw, ""
		}
	}
	addr = addr.Unmap()
	if who := a.inside[addr]; who != "" {
		return addr.String(), who
	}
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		return addr.String(), ""
	}
	key := addr.String()
	if a.outside[key] == "" {
		a.outside[key] = "集群外的地址 " + strconv.Itoa(len(a.outside)+1)
	}
	return a.outside[key], ""
}
