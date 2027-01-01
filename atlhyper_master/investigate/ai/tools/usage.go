package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// actionUsage query_cluster 看 CPU、内存用量的动作
const actionUsage = "usage"

const (
	// maxUsagePoints 一条曲线压成最多几个点
	maxUsagePoints = 14
	// maxUsageSpan 一次最长看多久（曲线的数据只留这么久）
	maxUsageSpan = absoluteRetention
)

// PodSeriesReader Pod 的资源曲线（podmetrics 满足）
type PodSeriesReader interface {
	PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error)
	// WorkloadSeries 一个工作负载所有 Pod 的曲线（kind 小写）
	WorkloadSeries(ctx context.Context, clusterID, namespace, kind, name, metric string, w podmetrics.Window) (*model.PodSeriesView, error)
}

// usageKinds 看得到用量的类型 → 查 Pod 曲线时的叫法（Pod 单独一种查法）
var usageKinds = map[string]string{"Pod": "pod", "Deployment": "deployment", "StatefulSet": "statefulset", "DaemonSet": "daemonset"}

// usageDescription query_cluster 说明里看用量的那几句
var usageDescription = fmt.Sprintf("看 CPU、内存用了多少用 usage（kind 为 Pod、Deployment、StatefulSet、DaemonSet；since 或 start / end 给时间，不填为最近 1 小时，最长 %s）："+
	"上限、申请、最高的一刻、现在与平均各占上限的百分之几，加一条压成最多 %d 个点的曲线（工作负载是各 Pod 的平均与最高的那个）；每格是平均，时间越长越平，找尖峰把时间缩到出事的那一阵。"+
	"throttling 是各容器被限流（CPU 用完了上限那一份、停下来等）的时间段占百分之几、最厉害的是哪个 Pod；collected 为 false 是没有数，⛔ 不当成没有被限。", spanText(maxUsageSpan), maxUsagePoints)

type usagePoint struct {
	At  string  `json:"at"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type usageMoment struct {
	At       string   `json:"at"`
	Value    float64  `json:"value"`
	LimitPct *float64 `json:"limitPct"` // 占上限的百分比；没有上限为 null
}

// usageCurve 一项资源的用量；没有数时只有 note
type usageCurve struct {
	Unit    string       `json:"unit"`
	Limit   *float64     `json:"limit"`
	Request *float64     `json:"request"`
	Peak    *usageMoment `json:"peak,omitempty"`
	Latest  *usageMoment `json:"latest,omitempty"`
	Average *float64     `json:"average,omitempty"`
	Points  []usagePoint `json:"points,omitempty"`
	Note    string       `json:"note,omitempty"`
}

// usageUnits 页面的单位 → 给模型的单位与除数（数是同一份，只换写法）
var usageUnits = map[string]struct {
	name string
	per  float64
}{model.PodUnitCores: {"millicores", 1e-3}, model.PodUnitBytes: {"MiB", 1024 * 1024}}

// queryUsage 一个 Pod 或工作负载的 CPU、内存用量（与服务详情、Pod 卡片同一个查询服务）
func queryUsage(ctx context.Context, d Deps, clusterID string, p queryClusterParams, now time.Time) (string, error) {
	kind, ok := usageKinds[p.Kind]
	if !ok {
		return "", fmt.Errorf("%w：usage 只能看 Pod、Deployment、StatefulSet、DaemonSet", toolkit.ErrInvalidParams)
	}
	if p.Namespace == "" || p.Name == "" {
		return "", fmt.Errorf("%w：usage 需要填写 namespace 与 name", toolkit.ErrInvalidParams)
	}
	from, to, err := absoluteOrSince(p.Since, p.Start, p.End, figureWindow, maxUsageSpan, now)
	if err != nil {
		return "", err
	}
	if hiddenOf(ctx).HasNamespace(p.Namespace) {
		return "", fmt.Errorf("%w：%s %s/%s", toolkit.ErrNotFound, p.Kind, p.Namespace, p.Name)
	}
	if d.Pods == nil {
		return "", errNotWired("Pod 的资源曲线")
	}
	read := func(metric string) (*model.PodSeriesView, error) {
		w := podmetrics.Window{From: from, To: to}
		if kind == "pod" {
			return d.Pods.PodSeries(ctx, clusterID, p.Namespace, p.Name, metric, w)
		}
		return d.Pods.WorkloadSeries(ctx, clusterID, p.Namespace, kind, p.Name, metric, w)
	}
	out := map[string]any{"kind": p.Kind, "namespace": p.Namespace, "name": p.Name,
		"from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339), "throttling": usageThrottling{Note: throttlingNotFound}}
	var failed []error
	for _, metric := range []string{metrics.PodMetricCPU, metrics.PodMetricMemory} {
		view, err := read(metric)
		if errors.Is(err, podmetrics.ErrWorkloadNotFound) {
			return "", fmt.Errorf("%w：%s %s/%s", toolkit.ErrNotFound, p.Kind, p.Namespace, p.Name)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("读 %s 的曲线: %w", metric, err))
			out[metric] = usageCurve{Note: "这一次没查到（查询失败），不能据此说没有用量"}
			continue
		}
		out[metric] = usageCurveOf(view)
		if metric == metrics.PodMetricCPU {
			out["throttling"] = throttlingOf(view.Throttling)
		}
	}
	if len(failed) == 2 {
		return "", errors.Join(failed...)
	}
	return marshal(out)
}

func usageCurveOf(v *model.PodSeriesView) usageCurve {
	unit := usageUnits[v.Unit]
	scaled := func(x float64) float64 { return math.Round(x/unit.per*10) / 10 }
	optional := func(x *float64) *float64 {
		if x == nil {
			return nil
		}
		s := scaled(*x)
		return &s
	}
	out := usageCurve{Unit: unit.name, Limit: optional(v.Limit), Request: optional(v.Request)}
	var notes []string
	if out.Limit == nil {
		notes = append(notes, "没有上限的数：有容器没设上限，或这个对象现在不在集群里，算不出占上限的百分之几")
	}
	if len(v.Points) == 0 {
		notes = append(notes, "这段时间没有采到它的用量（名字不对、当时不在，或没有接上这项采集），不是没有用")
		out.Note = strings.Join(notes, "；")
		return out
	}
	peak, sum := v.Points[0], 0.0
	for _, p := range v.Points {
		sum += p.Value
		if p.Max > peak.Max {
			peak = p
		}
	}
	last := v.Points[len(v.Points)-1]
	out.Peak = &usageMoment{At: peak.At, Value: scaled(peak.Max), LimitPct: peak.MaxLimitRatio}
	out.Latest = &usageMoment{At: last.At, Value: scaled(last.Max), LimitPct: last.MaxLimitRatio}
	average := scaled(sum / float64(len(v.Points)))
	out.Average = &average
	// 点太多时几格并一格：平均取平均、最高取最高，尖峰不丢
	size := (len(v.Points) + maxUsagePoints - 1) / maxUsagePoints
	for i := 0; i < len(v.Points); i += size {
		group := v.Points[i:min(i+size, len(v.Points))]
		pt, total := usagePoint{At: group[0].At}, 0.0
		for _, p := range group {
			total += p.Value
			pt.Max = max(pt.Max, p.Max)
		}
		pt.Avg, pt.Max = scaled(total/float64(len(group))), scaled(pt.Max)
		out.Points = append(out.Points, pt)
	}
	if v.Freshness.Stale && v.Freshness.LastAt != nil {
		notes = append(notes, "最后一个数是 "+*v.Freshness.LastAt+"，之后没有采到")
	}
	out.Note = strings.Join(notes, "；")
	return out
}
