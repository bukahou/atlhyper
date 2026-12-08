// list_changes：查最近的变更（发布、扩缩容、改配置、定时任务、封锁节点、AtlHyper 下发的写指令、AtlHyper 自己的设置修改），每条带来源
//
// 调查时先看「这段时间改过什么」：多数故障紧跟在一次变更之后。只读、0 级可用；不返回操作人。
package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/model"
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
	Entity       string   `json:"entity,omitempty" jsonschema:"只看这个对象：namespace/type/name，如 shop/deployment/checkout；节点写 _cluster/node/<名称>"`
	Kinds        []string `json:"kinds,omitempty" jsonschema:"只看这些种类：rollout（发布）、scale（扩缩容）、config_changed（改了 ConfigMap / Secret）、cronjob_started、job_finished、node_cordoned、node_uncordoned、command（AtlHyper 下发的写指令）、setting_changed（AtlHyper 自己的设置：外部探测、SLO 目标、告警条件、自带检测、AI 档位）"`
	SinceMinutes int      `json:"since_minutes,omitempty" jsonschema:"回看多少分钟，不填为 180"`
	Limit        int      `json:"limit,omitempty" jsonschema:"最多返回条数，不填为 30"`
	IncidentID   string   `json:"incident_id,omitempty" jsonschema:"按这起事件看：每条写明在它这一轮开始前 / 后多久（已算好，直接引用）；不填只写时刻"`
}

func changesTool(reader ChangesReader, incidents IncidentReader) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[changesParams]{
		Name: "list_changes",
		Refs: func(p changesParams) []toolkit.Ref { return entityKeyRef(p.Entity) },
		Description: "查询最近的变更：发布（镜像、资源、环境变量个数的前后，Pod 模板里改了哪一类）、扩缩容、ConfigMap / Secret 改过、定时任务开始与 Job 结束、封锁节点，" +
			"AtlHyper 下发的写指令，以及 AtlHyper 自己的设置修改（外部探测的配置、SLO 目标、告警条件、自带检测的开关、AI 档位；入口事件要看对外域名的探测配置有没有被改）。" +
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
			return listChanges(ctx, reader, clusterID, p, time.Now(), anchor)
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

// anchor 不为 nil 时每条写明在这起事件这一轮开始前 / 后多久
func listChanges(ctx context.Context, reader ChangesReader, clusterID string, p changesParams, now time.Time, anchor *time.Time) (string, error) {
	minutes := orDefault(p.SinceMinutes, defaultChangesMinutes)
	q := model.ChangeListQuery{
		ClusterID: clusterID,
		From:      now.Add(-time.Duration(minutes) * time.Minute).UTC(),
		To:        now.UTC(),
		EntityKey: p.Entity,
		Kinds:     p.Kinds,
		Limit:     orDefault(p.Limit, defaultChangesLimit),
	}
	out, err := reader.ListChanges(ctx, q)
	if err != nil {
		return "", fmt.Errorf("查询变更失败: %w", err)
	}
	return changesText(p.Entity, minutes, out, anchor), nil
}

// changesText 变更写成话给模型：每条「时间 · 对象 · 改了什么」，说法与变更列表同一份（changes.Describe）。
// 不给种类代码、详情的字段名与来源代码 —— 给了会被原样写进调查与复盘的正文（如「变更记录标注 resourcesChanged」）；
// 对象写「类型 命名空间/名字」，调别的工具时按类型、命名空间、名字传
func changesText(entity string, minutes int, out *model.ChangeListResponse, anchor *time.Time) string {
	scope := ""
	if entity != "" {
		scope = aiops.DescribeEntity(entity) + " "
	}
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
