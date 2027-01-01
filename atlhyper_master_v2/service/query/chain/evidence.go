package chain

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
)

// 一节里最多列几条
const (
	maxEvents     = 6
	maxContainers = 3
	maxNodePods   = 6
)

// Evidence 一环的证据：按这一环的类型从快照取几节原始证据，再按规则给一句判断。snap 为 nil 时只有判断。
// window 是故障链的时间轴：容器上一次被终止只有落在这里面才算这次的事
func Evidence(lane *model.ChainLane, snap *cluster.ClusterSnapshot, window model.ChainWindow) *model.LaneEvidence {
	return EvidenceWithRecorded(lane, snap, window, nil)
}

// EvidenceWithRecorded 同 Evidence；recorded 是这起事件进行期间记下的成员 K8s 事件：Pod 的 K8s 事件先读快照，
// 快照里已经没有的（K8s 过期了，或 Pod 已经不在）读记下的，并标明（EvidenceItem.Recorded）
func EvidenceWithRecorded(lane *model.ChainLane, snap *cluster.ClusterSnapshot, window model.ChainWindow, recorded []aiops.IncidentK8sEvent) *model.LaneEvidence {
	out := &model.LaneEvidence{LaneKey: lane.Key, Sections: []model.EvidenceSection{}}
	var nodeOK *nodeHealth
	if lane.Type == "pod" && (snap == nil || findPod(snap, lane.Entity.Namespace, lane.Entity.Name) == nil) {
		// Pod 已经不在快照里（或读不到快照）：只有记下的；一条都没有时不出这一节（与改版前一样）
		if sec, ok := podEvents(nil, recorded, lane.Entity.Namespace, lane.Entity.Name); ok {
			out.Sections = append(out.Sections, sec)
		}
	}
	if snap != nil {
		switch lane.Type {
		case "pod":
			if pod := findPod(snap, lane.Entity.Namespace, lane.Entity.Name); pod != nil {
				if d, ok := pod.Deletion(); ok {
					out.Sections = append(out.Sections, podDeletion(d))
				}
				events, _ := podEvents(snap.Events, recorded, pod.Summary.Namespace, pod.Summary.Name)
				out.Sections = append(out.Sections, events, podContainers(pod, window))
				if sec := podImageDrift(snap, pod); sec != nil {
					out.Sections = append(out.Sections, *sec)
				}
				// 所在节点的网卡这段时间断过才列：没断过、不知道时在节点那一环看
				if sec, dropped := nicSection(snap, pod.Summary.NodeName, window); dropped {
					out.Sections = append(out.Sections, sec)
				}
			}
		case "node":
			if node := findNode(snap, lane.Entity.Name); node != nil {
				h := nodeHealthOf(snap, node)
				nic, dropped := nicSection(snap, node.Summary.Name, window)
				h.nicDropped = dropped
				nodeOK = &h
				out.Sections = append(out.Sections, h.conditions, h.pods, nic)
			}
		case "service":
			if s := serviceNow(snap, lane.Entity.Namespace, lane.Entity.Name); s != nil {
				out.Sections = append(out.Sections, *s)
			}
		case "dependency":
			if s := dependencyNow(snap, lane); s != nil {
				out.Sections = append(out.Sections, *s)
			}
		}
	}
	out.Why = whyOf(lane, nodeOK)
	return out
}

func list(title string) model.EvidenceSection {
	return model.EvidenceSection{Kind: model.EvidenceKindList, Title: model.NewPhrase(title, nil), Items: []model.EvidenceItem{}, Rows: []model.EvidenceRow{}}
}

func kv(title string) model.EvidenceSection {
	return model.EvidenceSection{Kind: model.EvidenceKindKV, Title: model.NewPhrase(title, nil), Items: []model.EvidenceItem{}, Rows: []model.EvidenceRow{}}
}

// withItem 在 list 节里加一条
func withItem(sec model.EvidenceSection, tone model.Tone, code string, params map[string]any) model.EvidenceSection {
	sec.Items = append(sec.Items, model.EvidenceItem{Tone: tone, Text: model.NewPhrase(code, params)})
	return sec
}

// asList 原本是 kv 的节没有可列的值时改成 list（放一条说明）
func asList(sec model.EvidenceSection) model.EvidenceSection {
	sec.Kind, sec.Rows = model.EvidenceKindList, []model.EvidenceRow{}
	return sec
}

func numRow(code string, params map[string]any, v float64, unit string, tone model.Tone) model.EvidenceRow {
	return model.EvidenceRow{Label: model.NewPhrase(code, params), Value: &v, Unit: unit, Tone: tone}
}

// locked 调用人没有权限看的一节：只给标题与要的权限，不带内容
func locked(kind, title, permission string) model.EvidenceSection {
	sec := list(title)
	sec.Kind, sec.Locked, sec.Permission = kind, true, permission
	return sec
}

func findPod(snap *cluster.ClusterSnapshot, ns, name string) *cluster.Pod {
	for i := range snap.Pods {
		if p := &snap.Pods[i]; p.Summary.Namespace == ns && p.Summary.Name == name {
			return p
		}
	}
	return nil
}

func findNode(snap *cluster.ClusterSnapshot, name string) *cluster.Node {
	for i := range snap.Nodes {
		if n := &snap.Nodes[i]; n.Summary.Name == name {
			return n
		}
	}
	return nil
}

// podDeletion Pod 正在被删除：发起删除的时刻、宽限多久、什么时候到期（到期仍未结束会被强制结束）。
// 放在最前：这一环的没就绪、容器被结束要先对照删除
// podImageDrift 容器现在的 spec 镜像与模板不一致（与变更记录同一条规则 changes.PodImageDrifts）；都一致或比不了模板时为 nil
func podImageDrift(snap *cluster.ClusterSnapshot, pod *cluster.Pod) *model.EvidenceSection {
	drifts := changes.PodImageDrifts(snap, pod)
	if len(drifts) == 0 {
		return nil
	}
	sec := list(phrases.CodeEvidencePodImage)
	for _, d := range drifts {
		sec = withItem(sec, model.ToneWarn, phrases.CodeEvidencePodImageDrift, map[string]any{"container": d.Container, "image": d.Image, "template": d.Template})
	}
	return &sec
}

func podDeletion(d cluster.PodDeletion) model.EvidenceSection {
	return withItem(list(phrases.CodeEvidencePodDeletion), model.ToneWarn, phrases.CodeEvidencePodTerminating, map[string]any{
		"at": d.RequestedAt.UTC().Format(time.RFC3339), "graceSeconds": d.GraceSeconds, "deadlineAt": d.Deadline.UTC().Format(time.RFC3339),
	})
}

// podEvents 这个 Pod 的 K8s 事件，最近的在前：快照里的，加上记下的里快照已经没有的（同一个原因、同一类消息算同一条，
// 与记下时的合并口径 cluster.EventMessageClass 相同；标 Recorded）；
// 每行带上它自己的消息（EvidenceItem.Message）。
// ok 为假 = 两边都没有（节里只有「没有事件」一句）
func podEvents(events []cluster.Event, recorded []aiops.IncidentK8sEvent, ns, name string) (model.EvidenceSection, bool) {
	type line struct {
		typ, reason, message string
		count                int64
		last                 time.Time
		recorded             bool
	}
	var mine []line
	inSnap := map[[2]string]bool{}
	for _, e := range events {
		if e.InvolvedObject.Kind == "Pod" && e.InvolvedObject.Namespace == ns && e.InvolvedObject.Name == name {
			mine = append(mine, line{typ: e.Type, reason: e.Reason, message: e.Message, count: int64(e.Count), last: e.LastTimestamp})
			inSnap[[2]string{e.Reason, cluster.EventMessageClass(e.Message)}] = true
		}
	}
	for _, r := range recorded {
		if r.InvolvedKind == "Pod" && r.Namespace == ns && r.Name == name && !inSnap[[2]string{r.Reason, cluster.EventMessageClass(r.Message)}] {
			mine = append(mine, line{typ: r.Type, reason: r.Reason, message: r.Message, count: r.Count, last: r.LastAt, recorded: true})
		}
	}
	sec := list(phrases.CodeEvidenceK8sEvents)
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].last.After(mine[j].last) })
	for i, e := range mine {
		if i == maxEvents {
			break
		}
		tone := model.ToneOK
		if e.typ == "Warning" {
			tone = model.ToneCrit
		}
		sub := model.NewPhrase(phrases.CodeEvidenceLastAt, map[string]any{"at": e.last.UTC().Format(time.RFC3339)})
		sec.Items = append(sec.Items, model.EvidenceItem{Tone: tone, Text: model.NewPhrase(phrases.CodeEvidenceEvent, map[string]any{"reason": e.reason, "count": e.count}), Sub: &sub, Recorded: e.recorded, Message: e.message})
	}
	if len(sec.Items) == 0 {
		sec.Items = append(sec.Items, model.EvidenceItem{Tone: model.ToneOK, Text: model.NewPhrase(phrases.CodeEvidenceNoEvents, nil)})
		return sec, false
	}
	return sec, true
}

// podContainers 各容器的内存上限与请求、重启次数、上次被终止的原因（K8s 原样）
func podContainers(pod *cluster.Pod, window model.ChainWindow) model.EvidenceSection {
	sec := kv(phrases.CodeEvidenceContainers)
	text := func(code, container, value string, tone model.Tone) model.EvidenceRow {
		if value == "" {
			value = "—"
		}
		return model.EvidenceRow{Label: model.NewPhrase(code, map[string]any{"container": container}), Text: value, Tone: tone}
	}
	for i := range pod.Containers {
		if i == maxContainers {
			break
		}
		c := &pod.Containers[i]
		restartTone := model.ToneOK
		if c.RestartCount > 0 {
			restartTone = model.ToneWarn
		}
		restarts := float64(c.RestartCount)
		sec.Rows = append(sec.Rows,
			text(phrases.CodeKVMemoryLimit, c.Name, c.Limits["memory"], model.ToneOK),
			text(phrases.CodeKVMemoryRequest, c.Name, c.Requests["memory"], model.ToneOK),
			model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVRestarts, map[string]any{"container": c.Name}), Value: &restarts, Tone: restartTone},
			lastTerminationRow(c, window),
		)
	}
	return sec
}

// lastTerminationRow 上次被终止的原因：结束时刻落在时间轴里才算这次的事（OOMKilled / Error 标红）；
// 不在时间轴里的写明时刻、不标红（上一次的原因一直留在状态里，⛔ 不当作这次的原因）；时刻不知道或时间轴读不出时只提醒
func lastTerminationRow(c *cluster.PodContainerDetail, window model.ChainWindow) model.EvidenceRow {
	row := model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVLastTermination, map[string]any{"container": c.Name}), Text: c.LastTerminationReason, Tone: model.ToneOK}
	if c.LastTerminationReason == "" {
		row.Text = "—"
		return row
	}
	at, known := c.LastTerminatedAt()
	from, errFrom := time.Parse(time.RFC3339, window.From)
	to, errTo := time.Parse(time.RFC3339, window.To)
	switch {
	case !known || errFrom != nil || errTo != nil:
		row.Tone = model.ToneWarn
	case c.LastTerminationWithin(from, to):
		if c.LastTerminationReason == "OOMKilled" || c.LastTerminationReason == "Error" {
			row.Tone = model.ToneCrit
		}
	default:
		row.Label = model.NewPhrase(phrases.CodeKVLastTerminationEarlier, map[string]any{"container": c.Name, "at": at.UTC().Format(time.RFC3339)})
	}
	return row
}

// nodeHealth 节点的状况与上面的 Pod；排除节点的判断也用它
type nodeHealth struct {
	conditions model.EvidenceSection
	pods       model.EvidenceSection
	pressured  bool
	podsTotal  int
	podsOK     int
	// nicDropped 这段时间网卡断过：⛔ 不能按「没有压力、Pod 都正常」排除它
	nicDropped bool
}

var pressureTypes = map[string]bool{"MemoryPressure": true, "DiskPressure": true, "PIDPressure": true}

var okPodStatuses = map[string]bool{"Running": true, "Succeeded": true, "Completed": true}

func nodeHealthOf(snap *cluster.ClusterSnapshot, node *cluster.Node) nodeHealth {
	h := nodeHealth{conditions: kv(phrases.CodeEvidenceNodeConditions), pods: list(phrases.CodeEvidenceNodePods)}
	for _, c := range node.Conditions {
		bad := (pressureTypes[c.Type] && c.Status == "True") || (c.Type == "Ready" && c.Status != "True")
		if !pressureTypes[c.Type] && c.Type != "Ready" {
			continue
		}
		tone := model.ToneOK
		if bad {
			tone = model.ToneCrit
			h.pressured = true
		}
		h.conditions.Rows = append(h.conditions.Rows, model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVCondition, map[string]any{"type": c.Type}), Text: c.Status, Tone: tone})
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.NodeName != node.Summary.Name {
			continue
		}
		h.podsTotal++
		status := p.DisplayStatus()
		if okPodStatuses[status] {
			h.podsOK++
			continue
		}
		if len(h.pods.Items) < maxNodePods {
			text := model.NewPhrase(phrases.CodeEvidencePodStatus, map[string]any{"name": p.Summary.Name, "status": status})
			if status == cluster.PodStatusTerminating {
				text = model.NewPhrase(phrases.CodeEvidencePodBeingDeleted, map[string]any{"name": p.Summary.Name})
			}
			h.pods.Items = append(h.pods.Items, model.EvidenceItem{Tone: model.ToneWarn, Text: text})
		}
	}
	h.pods.Items = append(h.pods.Items, model.EvidenceItem{Tone: model.ToneOK, Text: model.NewPhrase(phrases.CodeEvidenceOthersOK, map[string]any{"ok": h.podsOK, "total": h.podsTotal})})
	return h
}

// serviceNow 服务现在的请求量、错误率、P95（APM 聚合）；快照里没有这个服务时为 nil
func serviceNow(snap *cluster.ClusterSnapshot, ns, name string) *model.EvidenceSection {
	if snap.OTel == nil {
		return nil
	}
	for _, s := range snap.OTel.APMServices {
		if s.Namespace != ns || s.Name != name {
			continue
		}
		sec := kv(phrases.CodeEvidenceServiceNow)
		rps, p95 := s.RPS, s.P95Ms
		errRow := model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVErrorRate, nil), Text: "—", Tone: model.ToneOK}
		if rps > 0 { // 没有请求时成功率是 0，算不出错误率
			errPct := (1 - s.SuccessRate) * 100
			errRow.Value, errRow.Unit, errRow.Text = &errPct, "percent", ""
		}
		sec.Rows = append(sec.Rows,
			model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVRPS, nil), Value: &rps, Unit: "rps", Tone: model.ToneOK},
			errRow,
			model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVP95, nil), Value: &p95, Unit: "ms", Tone: model.ToneOK},
		)
		return &sec
	}
	return nil
}
