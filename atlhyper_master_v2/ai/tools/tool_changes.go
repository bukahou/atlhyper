// list_changes：查最近的变更（发布、扩缩容、改配置、定时任务、封锁节点、AtlHyper 下发的写指令）
//
// 调查时先看「这段时间改过什么」：多数故障紧跟在一次变更之后。只读、0 级可用；不返回操作人。
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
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
	Kinds        []string `json:"kinds,omitempty" jsonschema:"只看这些种类：rollout（发布）、scale（扩缩容）、config_changed（改了 ConfigMap / Secret）、cronjob_started、job_finished、node_cordoned、node_uncordoned、command（AtlHyper 下发的写指令）"`
	SinceMinutes int      `json:"since_minutes,omitempty" jsonschema:"回看多少分钟，不填为 180"`
	Limit        int      `json:"limit,omitempty" jsonschema:"最多返回条数，不填为 30"`
}

// changeLine 返回给模型的单行
type changeLine struct {
	At     string          `json:"at"`
	Kind   string          `json:"kind"`
	Entity string          `json:"entity"`
	Detail json.RawMessage `json:"detail"`
	Source string          `json:"source"`
}

func changesTool(changes ChangesReader) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[changesParams]{
		Name: "list_changes",
		Refs: func(p changesParams) []toolkit.Ref { return entityKeyRef(p.Entity) },
		Description: "查询最近的变更：发布（镜像、资源、环境变量个数的前后）、扩缩容、ConfigMap / Secret 改过、定时任务开始与 Job 结束、封锁节点，" +
			"以及 AtlHyper 下发的写指令。按时间倒序。排查故障时先看出事前后改过什么。",
		Permission: toolkit.PermClusterRead,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["since_minutes"].Minimum = ptr(1.0)
			s.Properties["since_minutes"].Maximum = ptr(float64(maxChangesMinutes))
			s.Properties["limit"].Minimum = ptr(1.0)
			s.Properties["limit"].Maximum = ptr(float64(maxChangesLimit))
		},
		Handler: func(ctx context.Context, clusterID string, p changesParams) (string, error) {
			return listChanges(ctx, changes, clusterID, p, time.Now())
		},
	})
}

func listChanges(ctx context.Context, changes ChangesReader, clusterID string, p changesParams, now time.Time) (string, error) {
	minutes := orDefault(p.SinceMinutes, defaultChangesMinutes)
	q := model.ChangeListQuery{
		ClusterID: clusterID,
		From:      now.Add(-time.Duration(minutes) * time.Minute).UTC(),
		To:        now.UTC(),
		EntityKey: p.Entity,
		Kinds:     p.Kinds,
		Limit:     orDefault(p.Limit, defaultChangesLimit),
	}
	out, err := changes.ListChanges(ctx, q)
	if err != nil {
		return "", fmt.Errorf("查询变更失败: %w", err)
	}
	lines := make([]changeLine, 0, len(out.Items))
	for _, it := range out.Items {
		lines = append(lines, changeLine{At: it.At, Kind: it.Kind, Entity: it.Entity.Key, Detail: it.Detail, Source: it.Source})
	}
	b, err := json.Marshal(map[string]any{"changes": lines, "total": out.Total})
	if err != nil {
		return "", err
	}
	return string(b), nil
}
