// Package entrypath 入口路径：一个对外域名从外面进来经过哪些组件。
//
// 网关这一段（路由对象、路由挂的 Gateway、网关背后的工作负载）从快照里的 K8s 对象关系推；
// 网关之前的（隧道、集群内的外部负载均衡代理等）对象关系里看不出来，在集群设置里按集群声明一张清单——
// 声明了就表示这个集群所有从外面进来的入口都经过它。
// 用处：入口事件的「这段时间的变更和作业」把路径上组件的变更算作有关；调查的上下文写出这条路径。
package entrypath

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// EntryPaths 网关用（设置 → 集群 → 入口路径）
type EntryPaths interface {
	View(ctx context.Context, clusterID string) (*model.EntryPathView, error)
	Declare(ctx context.Context, clusterID string, in model.EntryComponentInput, actor string) (*model.EntryComponentView, error)
	Remove(ctx context.Context, clusterID string, id int64) error
}

// IncidentPaths 故障链与调查用：一起事件从外面到入口经过的组件；不是入口事件为 nil
type IncidentPaths interface {
	ForIncident(ctx context.Context, clusterID, subject string, probeHosts []string, snap *cluster.ClusterSnapshot) *Path
}

// SnapshotReader 集群最新的快照（datahub.Store 满足）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ClusterLookup 集群登记（database.ClusterRepository 满足）：没登记时 (nil, nil)
type ClusterLookup interface {
	GetByID(ctx context.Context, clusterID string) (*database.Cluster, error)
}

// 输入不合格的原因代码（页面按 字段 + 原因代码 写成话）
const (
	ProblemRequired   = "required"
	ProblemFormat     = "format"
	ProblemNotAllowed = "not_allowed"
	ProblemTooLong    = "too_long"
	ProblemDuplicate  = "duplicate"
	ProblemLimit      = "limit"
)

// ErrInvalidInput 声明的一项不合格（errors.As 取 *InputProblem 看是哪一项）
var ErrInvalidInput = errors.New("入口路径的声明不合格")

// InputProblem 不合格的那一项
type InputProblem struct {
	Field   string // namespace / kind / name / note；条数到上限时为 items
	Problem string
	Params  map[string]any
}

func (e *InputProblem) Error() string {
	return fmt.Sprintf("%s：%s %s %v", ErrInvalidInput.Error(), e.Field, e.Problem, e.Params)
}

func (e *InputProblem) Unwrap() error { return ErrInvalidInput }
