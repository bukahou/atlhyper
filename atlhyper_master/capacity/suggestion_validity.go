package capacity

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// rightsizingVersion 「申请的和实际用的」的算法版本，随结果存库；改了算建议的规则就加一，旧版本的记录在下一次计算前不给建议
const rightsizingVersion = 3 // 2：调低申请要证明首末之间一直有读数（按整点小时，见 lowerProof）；3：CPU 经常被限流算上限不够（见 withThrottled）

// rightsizingRecord 存库的「申请的和实际用的」：接口返回的结果加算法版本（改版前的记录没有 version，读出来为 0）
type rightsizingRecord struct {
	model.CapacityRightsizing
	Version int `json:"version"`
	// Throttled 被限流的排名，与它同一次取数、同一次算（不进资源建议的接口）；改版前的记录没有
	Throttled *model.ThrottledRanking `json:"throttled,omitempty"`
}

// suggestionsUnavailable 缓存的建议能不能用：版本、参数、计算时刻都对且没过一个计算间隔才能用；不能用时给原因。
// 计算时刻取库里的 computed_at（秒精度，截掉的小数只会让它显得更早）；有效期取计算间隔（与定时计算同一个配置）
func (s *Service) suggestionsUnavailable(r *database.CapacityResult, rec *rightsizingRecord) *model.RightsizingUnavailable {
	age := s.now().Sub(r.ComputedAt)
	code := ""
	switch {
	case rec.Version != rightsizingVersion:
		code = model.RightsizingOutdated
	case rec.Params != s.cfg.Params:
		code = model.RightsizingParamsChanged
	case age < 0:
		code = model.RightsizingClockAhead
	case age >= s.cfg.RefreshEvery:
		code = model.RightsizingExpired
	default:
		return nil
	}
	return &model.RightsizingUnavailable{Code: code, ValidUntil: r.ComputedAt.Add(s.cfg.RefreshEvery).UTC().Format(time.RFC3339)}
}

// checkAgainstSnapshot 生成方案前按当前快照核对建议的依据：工作负载与容器还在，原值（调高上限看上限，其余看申请）没变；
// 调低申请另要 Pod 数没变（省多少、每个 Pod 分到的用量都按当时的 Pod 数算）
func checkAgainstSnapshot(snap *cluster.ClusterSnapshot, it model.RightsizingItem) error {
	if snap == nil {
		return model.ErrCapacityNoSnapshot
	}
	sg := it.Suggestion
	spec := indexWorkloads(snap).specs[workloadKey(it.Workload.Kind, it.Workload.Namespace, it.Workload.Name)]
	if spec == nil {
		return model.ErrCapacityTargetMissing
	}
	for _, c := range spec.containers {
		if c.Name != sg.Container {
			continue
		}
		values := c.Requests
		if sg.Code == model.SuggestRaiseLimit {
			values = c.Limits
		}
		if now, known := quantity(values, sg.Resource); !known || !sameQuantity(now, sg.From) {
			return model.ErrCapacityStale
		}
		if sg.Code == model.SuggestLowerRequest && spec.pods != it.Pods {
			return model.ErrCapacityStale
		}
		return nil
	}
	return model.ErrCapacityTargetMissing
}

// sameQuantity 两个数量（都按 quantity 换算过）相同；都没写也算相同
func sameQuantity(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
