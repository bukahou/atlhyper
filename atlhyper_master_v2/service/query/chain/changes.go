package chain

import (
	"encoding/json"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

const (
	maxChainChanges   = 30
	deployBeforeOnset = 30 * time.Minute // 源头开始前多久之内的发布算「不久前」
	deployLookback    = 24 * time.Hour
)

// deployActions AtlHyper 下发的、会换掉 Pod 的写动作（与 K8s 侧的 rollout 同样算一次发布）
var deployActions = map[string]bool{command.ActionUpdateImage: true, command.ActionSetResources: true, command.ActionRestart: true}

// WithChanges 把时间轴内的变更放进链，并给出关于变更的结论。
// items 要覆盖事件开始前 24 小时到时间轴终点；rootOnset 为源头开始出问题的时刻（没有时用事件开始），rootNS 为源头的命名空间。
// recordingSince 为 AtlHyper 这次开始记录变更的时刻（零值 = 不知道）：落在回看范围里说明中间重启过，
// 停机期间的改配置、扩缩容可能没记下（发布按 ReplicaSet 补记了，回滚补不出来），这时不说「没有变更」「没有发布」
func WithChanges(c *model.IncidentChain, items []model.ChangeItem, rootOnset *time.Time, startedAt time.Time, rootNS string, recordingSince time.Time) {
	from, _ := time.Parse(time.RFC3339, c.Window.From)
	to, _ := time.Parse(time.RFC3339, c.Window.To)
	onset := startedAt
	if rootOnset != nil {
		onset = *rootOnset
	}
	c.Changes = []model.ChangeItem{}
	c.ChangeSummary = []model.Phrase{}
	var lastDeploy *model.ChangeItem
	var lastDeployAt time.Time
	deployIn24h := false
	for i := range items {
		it := items[i]
		at, err := time.Parse(time.RFC3339, it.At)
		if err != nil {
			continue
		}
		if !at.Before(from) && !at.After(to.Add(time.Minute)) {
			c.Changes = append(c.Changes, it)
		}
		if !isDeploy(it) {
			continue
		}
		if !at.Before(startedAt.Add(-deployLookback)) && !at.After(startedAt) {
			deployIn24h = true
		}
		if it.Entity.Namespace == rootNS && !at.After(onset) && onset.Sub(at) <= deployBeforeOnset && at.After(lastDeployAt) {
			lastDeploy, lastDeployAt = &items[i], at
		}
	}
	sort.SliceStable(c.Changes, func(i, j int) bool { return c.Changes[i].At > c.Changes[j].At })
	if len(c.Changes) > maxChainChanges {
		c.Changes = c.Changes[:maxChainChanges]
	}
	gap := !recordingSince.IsZero() && recordingSince.After(startedAt.Add(-deployLookback)) && !recordingSince.After(to.Add(time.Minute))
	if len(c.Changes) == 0 && !gap {
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(insight.CodeChangesNoneInWindow, nil))
	}
	switch {
	case lastDeploy != nil:
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(insight.CodeChangesDeployBeforeOnset, map[string]any{
			"namespace": lastDeploy.Entity.Namespace, "name": lastDeploy.Entity.Name, "at": lastDeploy.At,
			"minutes": int(onset.Sub(lastDeployAt).Minutes()),
		}))
	case gap:
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(insight.CodeChangesRecordingGap, map[string]any{"at": recordingSince.UTC().Format(time.RFC3339)}))
	case !deployIn24h:
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(insight.CodeChangesNoDeploy24h, nil))
	}
}

// isDeploy 是不是一次发布：K8s 侧的 rollout，或 AtlHyper 下发的换镜像 / 改资源 / 重启
func isDeploy(it model.ChangeItem) bool {
	switch it.Kind {
	case changes.KindRollout:
		return true
	case changes.KindCommand:
		var d struct {
			Action string `json:"action"`
		}
		return json.Unmarshal(it.Detail, &d) == nil && deployActions[d.Action]
	}
	return false
}
