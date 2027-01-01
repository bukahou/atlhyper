package chain

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const (
	maxChainChanges = 30
	// beforeStart 开始前多久之内算「不久前」：这段时间的变更也列出来（有关的列在外面、无关的折叠）；源头所在命名空间的发布另给一句结论（源头开始前这么久之内）
	beforeStart    = time.Duration(model.ChainChangesBeforeSeconds) * time.Second
	deployLookback = 24 * time.Hour
)

// deployActions AtlHyper 下发的、会换掉 Pod 的写动作（与 K8s 侧的 rollout 同样算一次发布）
var deployActions = map[string]bool{command.ActionUpdateImage: true, command.ActionSetResources: true, command.ActionRestart: true}

// WithChanges 把时间轴内的变更放进链，并给出关于变更的结论。时间轴起点之前、开始前 beforeStart 之内的也列出来
// （与事件有关的进 Changes，无关的进 OtherChanges）；列出的变更早于开始的写上早多久（BeforeStartSeconds）。
// items 要覆盖事件开始前 24 小时到时间轴终点；startedAt 为开始（复发过的是这一轮的起点）；rootOnset 为源头开始出问题的时刻（没有时用事件开始），rootNS 为源头的命名空间。
// recordingSince 为 AtlHyper 这次开始记录变更的时刻（零值 = 不知道）：落在回看范围里说明中间重启过，
// 停机期间的改配置、扩缩容可能没记下（发布按 ReplicaSet 补记了，回滚补不出来），这时不说「没有变更」「没有发布」
// related 为与这起事件有关的对象（变更对象键）：有关的进 Changes（默认列出），其余进 OtherChanges（页面折叠）；nil = 都算有关。
// own 为事件主体自己的对象（SubjectKeys），「先看这次发布」点名哪一次见 pickDeployBeforeOnset。
// 同一个对象在 changes.MergeWithin 之内的几次发布（一次同步常出两个版本）合成一行，改动的项合起来
func WithChanges(c *model.IncidentChain, items []model.ChangeItem, rootOnset *time.Time, startedAt time.Time, rootNS string, recordingSince time.Time, related, own map[string]bool) {
	from, _ := time.Parse(time.RFC3339, c.Window.From)
	to, _ := time.Parse(time.RFC3339, c.Window.To)
	onset := startedAt
	if rootOnset != nil {
		onset = *rootOnset
	}
	c.Changes = []model.ChangeItem{}
	c.OtherChanges = []model.ChangeItem{}
	c.ChangeSummary = []model.Phrase{}
	isRelated := func(it model.ChangeItem) bool { return related == nil || related[it.Entity.Key] }
	var listed []model.ChangeItem
	var candidates []deployCandidate
	deployIn24h := false
	for i := range items {
		it := items[i]
		at, err := time.Parse(time.RFC3339, it.At)
		if err != nil {
			continue
		}
		inWindow := !at.Before(from) && !at.After(to.Add(time.Minute))
		shortlyBefore := at.Before(from) && !at.Before(startedAt.Add(-beforeStart))
		if inWindow || shortlyBefore {
			listed = append(listed, it)
		}
		if !isDeploy(it) {
			continue
		}
		if !at.Before(startedAt.Add(-deployLookback)) && !at.After(startedAt) {
			deployIn24h = true
		}
		if !at.After(onset) && onset.Sub(at) <= beforeStart {
			if d := (deployCandidate{item: &items[i], at: at, closeness: closenessOf(it.Entity.Key, related, own)}); d.closeness == closenessOwn || it.Entity.Namespace == rootNS {
				candidates = append(candidates, d)
			}
		}
	}
	for _, it := range changes.MergeRollouts(listed) {
		if at, err := time.Parse(time.RFC3339, it.At); err == nil && at.Before(startedAt) {
			secs := int64(startedAt.Sub(at) / time.Second)
			it.BeforeStartSeconds = &secs
		}
		if isRelated(it) {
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
	if len(listed) == 0 && !gap {
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(phrases.CodeChangesNoneInWindow, nil))
	}
	switch lastDeploy := pickDeployBeforeOnset(candidates); {
	case lastDeploy != nil:
		c.Brief.Suspect = suspectOf(lastDeploy, onset)
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(phrases.CodeChangesDeployBeforeOnset, map[string]any{
			"namespace": lastDeploy.item.Entity.Namespace, "name": lastDeploy.item.Entity.Name, "at": lastDeploy.item.At,
			"minutes": int(onset.Sub(lastDeploy.at).Minutes()),
		}))
	case gap:
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(phrases.CodeChangesRecordingGap, map[string]any{"at": recordingSince.UTC().Format(time.RFC3339)}))
	case !deployIn24h:
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(phrases.CodeChangesNoDeploy24h, nil))
	}
}

// WithEntryPath 入口事件：路径上组件（reasons 的键为变更对象键）的变更算有关并写出为什么——已在「有关」里的补上理由，
// 折叠里的挪进「有关」；其余不动。在 WithChanges 之后调用；reasons 为空时什么也不改
func WithEntryPath(c *model.IncidentChain, reasons map[string]model.Phrase) {
	if len(reasons) == 0 {
		return
	}
	for i := range c.Changes {
		if r, ok := reasons[c.Changes[i].Entity.Key]; ok {
			c.Changes[i].Related = &r
		}
	}
	others := c.OtherChanges[:0]
	for _, it := range c.OtherChanges {
		if r, ok := reasons[it.Entity.Key]; ok {
			it.Related = &r
			c.Changes = append(c.Changes, it)
		} else {
			others = append(others, it)
		}
	}
	c.OtherChanges = others
	sort.SliceStable(c.Changes, func(i, j int) bool { return c.Changes[i].At > c.Changes[j].At })
	if len(c.Changes) > maxChainChanges {
		c.Changes = c.Changes[:maxChainChanges]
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

// RelatedKeys 与这起事件有关的对象（变更对象键）：事件的主体；故障链各环的对象，以及 Pod 的属主链与所在的节点、
// 服务背后的工作负载与它的 Pod 所在的节点（重启、封锁、网卡断开记在节点上；按快照认）；节点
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
			// 按属主链：ReplicaSet → Deployment、StatefulSet、DaemonSet、Job → CronJob
			if scope, ok := changes.PodScopeOf(snap, e.Namespace, e.Name); ok {
				for _, k := range scope.Keys {
					out[k] = true
				}
			}
		case "service", "ingress", "runtime":
			out[aiops.EntityKey(e.Namespace, "service", e.Name)] = true
			if snap != nil && e.Namespace != "" {
				t := resolveService(snap, e.Namespace, e.Name, e.Environment)
				workload(t.K8sNamespace, t.Kind, t.Workload) // 工作负载在落点的 K8s 命名空间里
				for _, p := range t.Pods {
					if p.Summary.NodeName != "" && !p.IsFinished() {
						out[aiops.EntityKey("", "node", p.Summary.NodeName)] = true
					}
				}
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

// WithUnrecordedOwners 故障链里 Pod 的属主是 AtlHyper 不记录变更的对象（自定义资源等）时，结论里写明是哪一个：
// 这时「有关」的变更只看得到 Pod 本身，⛔ 让空的「有关」被读成「它没改过」。同一个属主只写一次；没有快照时不加
func WithUnrecordedOwners(c *model.IncidentChain, snap *cluster.ClusterSnapshot) {
	if snap == nil {
		return
	}
	seen := map[string]bool{}
	for _, l := range c.Lanes {
		e := l.Entity
		if e.Kind != "pod" {
			continue
		}
		scope, ok := changes.PodScopeOf(snap, e.Namespace, e.Name)
		if !ok || scope.Unrecorded == nil {
			continue
		}
		key := e.Namespace + "/" + scope.Unrecorded.Kind + "/" + scope.Unrecorded.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		c.ChangeSummary = append(c.ChangeSummary, model.NewPhrase(phrases.CodeChangesOwnerUnrecorded, map[string]any{
			"pod": e.Name, "kind": scope.Unrecorded.Kind, "namespace": e.Namespace, "name": scope.Unrecorded.Name,
		}))
	}
}

// firstStartSlack 主控第一次启动到收到第一份快照隔多久以内算同一次启动
const firstStartSlack = 10 * time.Minute

// WithRecordingStart 开始前 24 小时里才开始看这个集群时（watched 非零），改写关于变更的结论。在 WithChanges 之后调用
func WithRecordingStart(c *model.IncidentChain, watched, recordingSince time.Time) {
	if watched.IsZero() {
		return
	}
	named := false
	kept := slices.DeleteFunc(c.ChangeSummary, func(p model.Phrase) bool {
		named = named || p.Code == phrases.CodeChangesDeployBeforeOnset
		switch p.Code {
		case phrases.CodeChangesNoneInWindow, phrases.CodeChangesNoDeploy24h:
			return true
		case phrases.CodeChangesRecordingGap: // 第一次启动不是重启
			return recordingSince.Sub(watched) < firstStartSlack
		}
		return false
	})
	if !named {
		started := model.NewPhrase(phrases.CodeChangesRecordingStarted, map[string]any{"at": watched.UTC().Format(time.RFC3339)})
		kept = append([]model.Phrase{started}, kept...)
	}
	c.ChangeSummary = kept
}
