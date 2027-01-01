package convert

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
)

// TroubledFirst 清单里不正常的在前：出错 → 有问题 → 其余，同一档照原来的先后。哪些行不正常与 AbnormalCounts 同一套规则；
// 没有正常与否之分的类不动。Pod 在取的时候就排好了（还要看重启次数），K8s 事件按时间排
func TroubledFirst(items any) {
	switch list := items.(type) {
	case []model.DeploymentItem:
		byTone(list, func(it *model.DeploymentItem) model.Tone { return it.Status.Tone })
	case []model.StatefulSetItem:
		byTone(list, func(it *model.StatefulSetItem) model.Tone { return it.Status.Tone })
	case []model.DaemonSetItem:
		byTone(list, func(it *model.DaemonSetItem) model.Tone { return it.Status.Tone })
	case []model.JobItem:
		byTone(list, func(it *model.JobItem) model.Tone { return jobTone(it.Result) })
	case []model.CronJobItem:
		byTone(list, func(it *model.CronJobItem) model.Tone {
			if it.LastRun == nil {
				return ""
			}
			return jobTone(it.LastRun.Result)
		})
	case []model.ServiceItem:
		byTone(list, func(it *model.ServiceItem) model.Tone { return it.Status.Tone })
	case []model.GatewayItem:
		byTone(list, func(it *model.GatewayItem) model.Tone { return model.Tone(it.Tone) })
	case []model.IngressItem:
		byTone(list, func(it *model.IngressItem) model.Tone { return it.Status.Tone })
	case []model.PVItem:
		byTone(list, func(it *model.PVItem) model.Tone { return it.Status.Tone })
	case []model.PVCItem:
		byTone(list, func(it *model.PVCItem) model.Tone { return it.Status.Tone })
	case []model.ResourceQuotaItem:
		byTone(list, func(it *model.ResourceQuotaItem) model.Tone { return it.Status.Tone })
	}
}

func jobTone(r model.JobResult) model.Tone {
	if r.Code == model.JobFailed {
		return model.ToneCrit
	}
	return ""
}

func byTone[I any](list []I, tone func(*I) model.Tone) {
	rank := func(it *I) int {
		switch tone(it) {
		case model.ToneCrit:
			return 0
		case model.ToneWarn:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(list, func(a, b I) int { return rank(&a) - rank(&b) })
}
