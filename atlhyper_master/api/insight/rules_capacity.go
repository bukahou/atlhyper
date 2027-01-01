package insight

import (
	"context"
	"fmt"
	"math"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// CapacitySource 容量页的数据：就是页面自己显示的预测列表（capacity.Service 满足）
type CapacitySource interface {
	Forecasts(ctx context.Context, clusterID string) (*model.CapacityForecastList, error)
}

// buildCapacity 容量页：最先用完的是谁、现在多少、约几天后满（已经满了单说）；没有会满的说没有，都还估不出来的说数据不够；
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
		out.Headline = model.NewPhrase(phrases.CodeCapacityNone, nil)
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
		nothingRunsOut(out, list)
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
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeCapacityOverRequested, map[string]any{"services": o.Services, "memBytes": o.Bytes}))
	}
	if u := list.Summary.UnderRequested; u.Count > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeCapacityUnderRequested, map[string]any{"count": u.Count}))
	}
	return out, nil
}

// nothingRunsOut 没有哪一项看得出会用完：估得出来的都不会满，才说没有会用完的，估不出来的另写有几项；
// 一项都估不出来时说明为什么、还要几天
func nothingRunsOut(out *model.Insight, list *model.CapacityForecastList) {
	unknown, short, longest := 0, 0, 0
	for _, item := range list.Items {
		switch item.Eta.State {
		case model.CapacityEtaInsufficient:
			unknown, short, longest = unknown+1, short+1, max(longest, item.Days)
		case model.CapacityEtaAfterJump:
			unknown++
		}
	}
	switch {
	case unknown < len(list.Items):
		out.Headline = model.NewPhrase(phrases.CodeCapacityNothingSoon, nil)
		if unknown > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeCapacityNotCounted, map[string]any{"count": unknown}))
		}
	case short > 0: // 每天多一天的数据：最多的那一项最先够
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeCapacityNotEnoughData, map[string]any{"days": longest, "minDays": list.Params.MinDays, "left": max(list.Params.MinDays-longest, 1)})
	default:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeCapacityJustJumped, nil)
	}
}

// capacityCodes 各种类「最先用完」与「已经满了」的句子
var capacityCodes = map[string][2]string{
	model.CapacityKindVolume:      {phrases.CodeCapacityFirstVolume, phrases.CodeCapacityFullVolume},
	model.CapacityKindNodeMemory:  {phrases.CodeCapacityFirstNode, phrases.CodeCapacityFullNode},
	model.CapacityKindNodeDisk:    {phrases.CodeCapacityFirstDisk, phrases.CodeCapacityFullDisk},
	model.CapacityKindMachineDisk: {phrases.CodeCapacityFirstMachine, phrases.CodeCapacityFullMachine},
	model.CapacityKindPodSlots:    {phrases.CodeCapacityFirstPods, phrases.CodeCapacityFullPods},

	model.CapacityKindNodeDataDisk:    {phrases.CodeCapacityFirstDataDisk, phrases.CodeCapacityFullDataDisk},
	model.CapacityKindMachineDataDisk: {phrases.CodeCapacityFirstDataDisk, phrases.CodeCapacityFullDataDisk},
}

// capacityPhrase 按种类选句子（first：最先用完；否则已经满了）；存储卷带命名空间与名字，节点与机器带名字（磁盘再带挂载点），集群不带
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
	case model.CapacityKindNodeDisk, model.CapacityKindMachineDisk, model.CapacityKindNodeDataDisk, model.CapacityKindMachineDataDisk:
		params["name"], params["mount"] = f.Subject.Name, f.Mount
	}
	return model.NewPhrase(code, params)
}
