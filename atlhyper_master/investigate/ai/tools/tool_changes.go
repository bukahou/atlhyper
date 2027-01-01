// list_changes：查最近的变更（发布、扩缩容、改配置、定时任务、封锁节点、AtlHyper 下发的写指令、AtlHyper 自己的设置修改），每条带来源
//
// 调查时先看「这段时间改过什么」：多数故障紧跟在一次变更之后。只读、0 级可用；不返回操作人。
package tools

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const (
	defaultChangesMinutes = 180
	maxChangesMinutes     = 30 * 24 * 60
	defaultChangesLimit   = 30
	maxChangesLimit       = 100
)

// ChangesReader 变更时间线（service.Query 满足）
type ChangesReader interface {
	ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error)
}

type changesParams struct {
	Entity       string   `json:"entity,omitempty" jsonschema:"只看这个对象：namespace/type/name，type 写对象实际的类型（如 shop/deployment/checkout、shop/statefulset/db）；只知道链路里的服务名时写 namespace/service/<服务名>，会按服务与工作负载的对应认到它的 Deployment 等，结果里写明认到了谁；节点写 _cluster/node/<名称>。Pod 写 namespace/pod/<名字>，会按它的属主（Deployment、StatefulSet、DaemonSet、Job 等）一起查；不知道属主时按 Pod 查，不要拿 Pod 名当 Deployment 名"`
	Kinds        []string `json:"kinds,omitempty" jsonschema:"只看这些种类：rollout（发布）、scale（扩缩容）、config_changed（改了 ConfigMap / Secret）、cronjob_started、job_finished、node_cordoned、node_uncordoned、node_rebooted（节点重启）、node_nic_down（节点的网卡断开过）、command（AtlHyper 下发的写指令）、setting_changed（AtlHyper 自己的设置：外部探测、SLO 目标、告警条件、自带检测、AI 档位）、pod_image_changed（Pod 的镜像被就地改动、换回，或主控启动时发现与模板不一致）"`
	SinceMinutes int      `json:"since_minutes,omitempty" jsonschema:"回看多少分钟，不填为 180"`
	Limit        int      `json:"limit,omitempty" jsonschema:"最多返回条数，不填为 30"`
	IncidentID   string   `json:"incident_id,omitempty" jsonschema:"按这起事件看：每条写明在它这一轮开始前 / 后多久（已算好，直接引用）；不填只写时刻"`
}

func changesTool(reader ChangesReader, incidents IncidentReader, snapshots SnapshotReader) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[changesParams]{
		Name:               "list_changes",
		ReadsWithoutHidden: true,
		Refs:               func(p changesParams) []toolkit.Ref { return entityKeyRef(p.Entity) },
		Description: "查询最近的变更：发布（镜像、资源、环境变量个数的前后，Pod 模板里改了哪一类）、扩缩容、ConfigMap / Secret 改过、定时任务开始与 Job 结束、封锁节点、节点重启、节点的网卡断开过、Pod 的镜像被就地改动（不经发布，记在 Pod 上），" +
			"AtlHyper 下发的写指令，以及 AtlHyper 自己的设置修改（外部探测的配置、SLO 目标、告警条件、自带检测的开关、AI 档位；入口事件要看对外域名的探测配置有没有被改）。" +
			"按对象查时：「最近 N 分钟没有变更」是认到了对象、这段时间没有记录；写「集群里现在没有…」「对不上工作负载」「没采到」的是没认到对象，不说明它没改过，照给出的相近名字再查。" +
			"发布的那几条另写之后有没有变差（错误变多、变慢从多少到多少，现在好了没有；后台在发布后 15 分钟、30 分钟各看一次，与总览、服务页同一份，不用自己再比）；没写的是以前的发布，或看不到它的请求。" +
			"每条写明来源（AtlHyper 下发、Argo CD 同步、HPA、滚动重启、手动、认不出）。按时间倒序。排查故障时先看出事前后改过什么；" +
			"给 incident_id 时每条写明在这起事件这一轮开始前 / 后多久，说早晚多久照它写，不要自己拿两个时刻相减。",
		Permission:  toolkit.PermClusterRead,
		Sensitivity: toolkit.S0Shape,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["since_minutes"].Minimum = ptr(1.0)
			s.Properties["since_minutes"].Maximum = ptr(float64(maxChangesMinutes))
			s.Properties["limit"].Minimum = ptr(1.0)
			s.Properties["limit"].Maximum = ptr(float64(maxChangesLimit))
		},
		Handler: func(ctx context.Context, clusterID string, p changesParams) (string, error) {
			anchor, err := incidentRoundStart(ctx, incidents, p.IncidentID)
			if err != nil {
				return "", err
			}
			var snap *cluster.ClusterSnapshot
			if p.Entity != "" && snapshots != nil {
				// 读不到快照时 snap 为 nil：只查给的对象本身，Pod 写明认不出属主
				snap, _ = snapshots.GetSnapshot(clusterID)
				// 名单命名空间里的对象按集群里没有它来认：与点名一个不存在的对象同样回答
				if ns, _, _ := aiops.SplitEntityKey(p.Entity); hiddenOf(ctx).HasNamespace(ns) {
					snap, _ = toolkit.HideTestToolsIn(snap, hiddenOf(ctx))
				}
			}
			return listChanges(ctx, visibleChangesReader{inner: reader, hidden: hiddenOf(ctx)}, snap, clusterID, p, time.Now(), anchor)
		},
	})
}

// incidentRoundStart 这起事件这一轮的开始（与事件页同一个口径）；没给事件为 nil，给了但没有这起事件报参数错
func incidentRoundStart(ctx context.Context, incidents IncidentReader, incidentID string) (*time.Time, error) {
	if incidentID == "" {
		return nil, nil
	}
	if incidents == nil {
		return nil, errNotWired("事件")
	}
	detail, err := incidents.GetAIOpsIncidentDetail(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件详情失败: %w", err)
	}
	if detail == nil {
		return nil, fmt.Errorf("%w：没有事件 %s", toolkit.ErrInvalidParams, incidentID)
	}
	at := detail.RoundStartedAt
	if at.IsZero() {
		at = detail.StartedAt
	}
	return &at, nil
}

// anchor 不为 nil 时每条写明在这起事件这一轮开始前 / 后多久；snap 用来按对象的属主链认要查什么（nil = 只查给的对象本身）
func listChanges(ctx context.Context, reader ChangesReader, snap *cluster.ClusterSnapshot, clusterID string, p changesParams, now time.Time, anchor *time.Time) (string, error) {
	minutes := orDefault(p.SinceMinutes, defaultChangesMinutes)
	q := model.ChangeListQuery{
		ClusterID: clusterID,
		From:      now.Add(-time.Duration(minutes) * time.Minute).UTC(),
		To:        now.UTC(),
		Kinds:     p.Kinds,
		Limit:     orDefault(p.Limit, defaultChangesLimit),
	}
	if p.Entity == "" {
		out, err := reader.ListChanges(ctx, q)
		if err != nil {
			return "", fmt.Errorf("查询变更失败: %w", err)
		}
		return changesText("", minutes, out, anchor) + recordedNote(out), nil
	}
	scope := resolveChangeScope(snap, p.Entity, hiddenOf(ctx))
	own, err := listChangesOf(ctx, reader, q, scope.keys)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, n := range scope.notes {
		b.WriteString(n + "\n")
	}
	if !scope.unrecorded {
		b.WriteString(scopedChangesText(scope, minutes, own, anchor) + recordedNote(own))
		return b.String(), nil
	}
	if len(scope.keys) > 0 {
		if len(own.Items) == 0 {
			fmt.Fprintf(&b, "这个 Pod 本身最近 %d 分钟没有 AtlHyper 下发的操作\n", minutes)
		} else {
			b.WriteString(changesText("这个 Pod 本身", minutes, own, anchor) + "\n")
		}
	}
	nsq := q
	nsq.Namespace = scope.namespace
	others, err := reader.ListChanges(ctx, nsq)
	if err != nil {
		return "", fmt.Errorf("查询变更失败: %w", err)
	}
	others = withoutItems(others, own)
	if len(others.Items) == 0 {
		fmt.Fprintf(&b, "同命名空间 %s 最近 %d 分钟没有记到别的变更", scope.namespace, minutes)
	} else {
		b.WriteString(changesText("同命名空间 "+scope.namespace+" 里其他对象", minutes, others, anchor))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// listChangesOf 几个对象的变更合在一起（按时间倒序、最多 q.Limit 条；total 相加）
func listChangesOf(ctx context.Context, reader ChangesReader, q model.ChangeListQuery, keys []string) (*model.ChangeListResponse, error) {
	merged := &model.ChangeListResponse{Items: []model.ChangeItem{}}
	for _, key := range keys {
		kq := q
		kq.EntityKey = key
		out, err := reader.ListChanges(ctx, kq)
		if err != nil {
			return nil, fmt.Errorf("查询变更失败: %w", err)
		}
		merged.Items = append(merged.Items, out.Items...)
		merged.Total += out.Total
		merged.RecordedSince = out.RecordedSince // 按集群记的，各对象都一样
	}
	sort.SliceStable(merged.Items, func(i, j int) bool { return merged.Items[i].At > merged.Items[j].At })
	if len(merged.Items) > q.Limit {
		merged.Items = merged.Items[:q.Limit]
	}
	return merged, nil
}

// withoutItems 去掉已经列过的（同命名空间那一段不重复 Pod 本身的）
func withoutItems(all, listed *model.ChangeListResponse) *model.ChangeListResponse {
	seen := map[string]bool{}
	for _, it := range listed.Items {
		seen[it.ID] = true
	}
	out := &model.ChangeListResponse{Items: []model.ChangeItem{}, Total: all.Total}
	for _, it := range all.Items {
		if it.ID != "" && seen[it.ID] {
			out.Total--
			continue
		}
		out.Items = append(out.Items, it)
	}
	return out
}

// scopedChangesText 按对象查到的变更：查了不止一个对象时写出查了哪些；没查到时写明，集群里现在没有这个对象时也写明
func scopedChangesText(scope changeScope, minutes int, out *model.ChangeListResponse, anchor *time.Time) string {
	if len(out.Items) > 0 {
		text := changesText(scope.subject, minutes, out, anchor)
		if scope.checked != "" {
			text = strings.Replace(text, "（新的在前）", "（查了 "+scope.checked+"；新的在前）", 1)
		}
		return text
	}
	switch {
	case scope.unidentified:
		return fmt.Sprintf("按这个名字最近 %d 分钟没查到记录；对象没认到，这不说明它没改过：用对的名字再查一次", minutes)
	case scope.missing:
		return fmt.Sprintf("%s最近 %d 分钟没查到变更记录（集群里现在没有 %s：可能已经删掉）", spaced(scope.subject), minutes, scope.subject)
	case scope.checked != "":
		return fmt.Sprintf("%s最近 %d 分钟没有变更（查了 %s）", spaced(scope.subject), minutes, scope.checked)
	}
	return fmt.Sprintf("%s最近 %d 分钟没有变更", spaced(scope.subject), minutes)
}

// recordedNote 问的这段时间里才开始看这个集群时补一句：再往前没有记录不等于没有变更
func recordedNote(out *model.ChangeListResponse) string {
	if out.RecordedSince == nil {
		return ""
	}
	return "\n（从 " + *out.RecordedSince + " 才开始看这个集群，再往前有没有变更不知道）"
}

// spaced 开头那句的对象后面接「最近…」：以全角括号结尾时不再加空格
func spaced(subject string) string {
	if subject == "" || strings.HasSuffix(subject, "）") {
		return subject
	}
	return subject + " "
}

// changesText 变更写成话给模型：每条「时间 · 对象 · 改了什么」，说法与变更列表同一份（changes.Describe）。
// 不给种类代码、详情的字段名与来源代码 —— 给了会被原样写进调查与复盘的正文（如「变更记录标注 resourcesChanged」）；
// 对象写「类型 命名空间/名字」，调别的工具时按类型、命名空间、名字传。scope 是开头那句的对象（已写好的话），空 = 不限对象
func changesText(scope string, minutes int, out *model.ChangeListResponse, anchor *time.Time) string {
	scope = spaced(scope)
	if len(out.Items) == 0 {
		return fmt.Sprintf("%s最近 %d 分钟没有变更", scope, minutes)
	}
	var b strings.Builder
	if out.Total > int64(len(out.Items)) {
		fmt.Fprintf(&b, "%s最近 %d 分钟的变更共 %d 条，下面是最近的 %d 条（新的在前）：\n", scope, minutes, out.Total, len(out.Items))
	} else {
		fmt.Fprintf(&b, "%s最近 %d 分钟的变更共 %d 条（新的在前）：\n", scope, minutes, len(out.Items))
	}
	for _, it := range out.Items {
		title, sub := changes.Describe(it)
		if after := releasecompare.DescribeAfter(it, time.Now()); after != "" {
			sub = append(sub, after)
		}
		what := title
		if len(sub) > 0 {
			what += "（" + strings.Join(sub, "；") + "）"
		}
		fmt.Fprintf(&b, "- %s%s · %s · %s\n", it.At, relativeToRound(it.At, anchor), aiops.DescribeEntity(it.Entity.Key), what)
	}
	return strings.TrimRight(b.String(), "\n")
}

// relativeToRound 「（这一轮开始前 / 后多久）」；没给事件或时刻读不出为空串
func relativeToRound(at string, anchor *time.Time) string {
	if anchor == nil {
		return ""
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	d := anchor.Sub(t).Round(time.Minute)
	switch {
	case d == 0:
		return "（这一轮开始时）"
	case d > 0:
		return "（这一轮开始前 " + hoursMinutes(d) + "）"
	default:
		return "（这一轮开始后 " + hoursMinutes(-d) + "）"
	}
}

// hoursMinutes 「N 小时 M 分钟」（整点不写 0 分钟；不到一小时只写分钟）
func hoursMinutes(d time.Duration) string {
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h == 0:
		return fmt.Sprintf("%d 分钟", m)
	case m == 0:
		return fmt.Sprintf("%d 小时", h)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", h, m)
}
