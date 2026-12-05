package chain

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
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
// related 为与这起事件有关的对象（变更对象键）：有关的进 Changes（默认列出），其余进 OtherChanges（页面折叠）；nil = 都算有关。
// 同一个对象在 mergeWithin 之内的几次发布（一次同步常出两个版本）合成一行，改动的项合起来
func WithChanges(c *model.IncidentChain, items []model.ChangeItem, rootOnset *time.Time, startedAt time.Time, rootNS string, recordingSince time.Time, related map[string]bool) {
	from, _ := time.Parse(time.RFC3339, c.Window.From)
	to, _ := time.Parse(time.RFC3339, c.Window.To)
	onset := startedAt
	if rootOnset != nil {
		onset = *rootOnset
	}
	c.Changes = []model.ChangeItem{}
	c.OtherChanges = []model.ChangeItem{}
	c.ChangeSummary = []model.Phrase{}
	var inWindow []model.ChangeItem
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
			inWindow = append(inWindow, it)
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
	for _, it := range mergeRollouts(inWindow) {
		if related == nil || related[it.Entity.Key] {
			c.Changes = append(c.Changes, it)
		} else {
			c.OtherChanges = append(c.OtherChanges, it)
		}
	}
	for _, list := range []*[]model.ChangeItem{&c.Changes, &c.OtherChanges} {
		sort.SliceStable(*list, func(i, j int) bool { return (*list)[i].At > (*list)[j].At })
		if len(*list) > maxChainChanges {
			*list = (*list)[:maxChainChanges]
		}
	}
	gap := !recordingSince.IsZero() && recordingSince.After(startedAt.Add(-deployLookback)) && !recordingSince.After(to.Add(time.Minute))
	if len(inWindow) == 0 && !gap {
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

// mergeWithin 同一个对象的几次发布隔多久以内算同一次（一次同步常在几十秒内出两个版本）
const mergeWithin = time.Minute

// mergeRollouts 同一个对象在 mergeWithin 之内的几次发布合成一行：取先到的那一条的时刻与编号，改动的项合起来（mergeDetail）
func mergeRollouts(items []model.ChangeItem) []model.ChangeItem {
	sorted := append([]model.ChangeItem(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At < sorted[j].At })
	out := make([]model.ChangeItem, 0, len(sorted))
	last := map[string]int{} // 对象键 → out 里它最近一次发布的下标
	for _, it := range sorted {
		if it.Kind == changes.KindRollout {
			if i, ok := last[it.Entity.Key]; ok {
				prev, _ := time.Parse(time.RFC3339, out[i].At)
				at, _ := time.Parse(time.RFC3339, it.At)
				if at.Sub(prev) <= mergeWithin {
					out[i].Detail = mergeDetail(out[i].Detail, it.Detail)
					continue
				}
			}
			last[it.Entity.Key] = len(out)
		}
		out = append(out, it)
	}
	return out
}

// mergeDetail 两次发布的改动合起来：同名的开关取「或」、列表接起来，其余取先到的
func mergeDetail(a, b json.RawMessage) json.RawMessage {
	var ma, mb map[string]json.RawMessage
	if json.Unmarshal(a, &ma) != nil || json.Unmarshal(b, &mb) != nil {
		return a
	}
	if ma == nil {
		ma = map[string]json.RawMessage{}
	}
	for k, vb := range mb {
		va, ok := ma[k]
		if !ok {
			ma[k] = vb
			continue
		}
		var ba, bb bool
		var la, lb []json.RawMessage
		switch {
		case json.Unmarshal(va, &ba) == nil && json.Unmarshal(vb, &bb) == nil:
			ma[k], _ = json.Marshal(ba || bb)
		case json.Unmarshal(va, &la) == nil && json.Unmarshal(vb, &lb) == nil:
			ma[k], _ = json.Marshal(append(la, lb...))
		}
	}
	out, err := json.Marshal(ma)
	if err != nil {
		return a
	}
	return out
}

// RelatedKeys 与这起事件有关的对象（变更对象键）：事件的主体；故障链各环的对象，以及 Pod 所属、服务背后的工作负载（按快照认）；节点
func RelatedKeys(c *model.IncidentChain, subject string, snap *cluster.ClusterSnapshot) map[string]bool {
	out := map[string]bool{}
	if subject != "" {
		out[subject] = true
	}
	workload := func(ns, kind, name string) {
		if name != "" {
			out[aiops.EntityKey(ns, strings.ToLower(kind), name)] = true
		}
	}
	for _, l := range c.Lanes {
		e := l.Entity
		if e.Host != "" { // 入口、外部探测的那几行：这个域名的探测配置、SLO 目标改了也有关
			out[aiops.EntityKey("", "host", e.Host)] = true
		}
		switch e.Kind {
		case "pod":
			out[aiops.EntityKey(e.Namespace, "pod", e.Name)] = true
			if snap != nil {
				kind, name := snap.PodWorkload(e.Namespace, e.Name)
				workload(e.Namespace, kind, name)
			}
		case "service", "ingress", "runtime":
			out[aiops.EntityKey(e.Namespace, "service", e.Name)] = true
			if snap != nil && e.Namespace != "" {
				t := snap.ResolveService(e.Namespace, e.Name)
				workload(e.Namespace, t.Kind, t.Workload)
			}
		case "node":
			out[aiops.EntityKey("", "node", e.Name)] = true
		}
	}
	return out
}

// AddSettingKeys 开立事件的告警条件、自带检测（与它盯的域名）改了也算有关
func AddSettingKeys(related map[string]bool, conditionID string, detector *aiops.IncidentDetector) {
	if conditionID != "" {
		related[aiops.EntityKey("", "alert_condition", conditionID)] = true
	}
	if detector != nil {
		related[aiops.EntityKey("", "detector", detector.Key)] = true
		if detector.Target != "" {
			related[aiops.EntityKey("", "host", detector.Target)] = true
		}
	}
}
