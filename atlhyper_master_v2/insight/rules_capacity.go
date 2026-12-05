package insight

import (
	"context"
	"fmt"
	"math"

	"AtlHyper/atlhyper_master_v2/model"
)

// CapacitySource 容量页的数据：就是页面自己显示的预测列表（capacity.Service 满足）
type CapacitySource interface {
	Forecasts(ctx context.Context, clusterID string) (*model.CapacityForecastList, error)
}

// buildCapacity 容量页：最先用完的是谁、现在多少、约几天后满（已经满了单说）；没有会满的说没有；
// 补一句申请多了的内存合计、申请不够的有几个。数据与页面同一份（几小时算一次的结果）
func buildCapacity(ctx context.Context, src CapacitySource, req Request) (*model.Insight, error) {
	if req.ClusterID == "" {
		return nil, fmt.Errorf("%w: 缺少 cluster_id", ErrInvalidParams)
	}
	list, err := src.Forecasts(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	if list.ComputedAt == "" || len(list.Items) == 0 {
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeCapacityNone, nil)
		return out, nil
	}

	var first *model.CapacityForecast
	if f := list.Summary.First; f != nil {
		for i := range list.Items {
			if list.Items[i].Key == f.Key {
				first = &list.Items[i]
			}
		}
	}
	switch {
	case first == nil:
		out.Headline = model.NewPhrase(CodeCapacityNothingSoon, nil)
	case first.Eta.State == model.CapacityEtaAlready:
		out.Tone = model.ToneCrit
		out.Headline = capacityPhrase(first, false, nil)
	default:
		switch first.Tone {
		case "crit":
			out.Tone = model.ToneCrit
		case "warn":
			out.Tone = model.ToneWarn
		}
		out.Headline = capacityPhrase(first, true,
			map[string]any{"pct": math.Round(first.NowPct), "days": math.Max(1, math.Round(*first.Eta.Days))})
	}

	if o := list.Summary.OverRequested; o.Services > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeCapacityOverRequested, map[string]any{"services": o.Services, "memBytes": o.Bytes}))
	}
	if u := list.Summary.UnderRequested; u.Count > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeCapacityUnderRequested, map[string]any{"count": u.Count}))
	}
	return out, nil
}

// capacityCodes 各种类「最先用完」与「已经满了」的句子
var capacityCodes = map[string][2]string{
	model.CapacityKindVolume:     {CodeCapacityFirstVolume, CodeCapacityFullVolume},
	model.CapacityKindNodeMemory: {CodeCapacityFirstNode, CodeCapacityFullNode},
	model.CapacityKindNodeDisk:   {CodeCapacityFirstDisk, CodeCapacityFullDisk},
	model.CapacityKindPodSlots:   {CodeCapacityFirstPods, CodeCapacityFullPods},
}

// capacityPhrase 按种类选句子（first：最先用完；否则已经满了）；存储卷带命名空间与名字，节点带名字（系统盘再带挂载点），集群不带
func capacityPhrase(f *model.CapacityForecast, first bool, params map[string]any) model.Phrase {
	if params == nil {
		params = map[string]any{}
	}
	codes, ok := capacityCodes[f.Kind]
	if !ok {
		codes = capacityCodes[model.CapacityKindPodSlots]
	}
	code := codes[1]
	if first {
		code = codes[0]
	}
	switch f.Kind {
	case model.CapacityKindVolume:
		params["namespace"], params["name"] = f.Subject.Namespace, f.Subject.Name
	case model.CapacityKindNodeMemory:
		params["name"] = f.Subject.Name
	case model.CapacityKindNodeDisk:
		params["name"], params["mount"] = f.Subject.Name, f.Mount
	}
	return model.NewPhrase(code, params)
}
