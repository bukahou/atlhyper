package database

import (
	"context"
	"database/sql"
	"time"
)

// AlertCondition 告警条件的存储（A5）
type AlertCondition struct {
	ID         string
	ClusterID  string
	Name       string
	Source     string
	TargetJSON string
	Metric     string
	Op         string
	Threshold  float64
	Unit       string
	ForSeconds int
	Severity   string
	Enabled    bool
	CreatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// AlertConditionRepository 告警条件
type AlertConditionRepository interface {
	// List 某个集群的条件（按建立时间）；clusterID 为空 = 所有集群
	List(ctx context.Context, clusterID string) ([]*AlertCondition, error)
	// Get 没有时返回 nil, nil
	Get(ctx context.Context, id string) (*AlertCondition, error)
	Count(ctx context.Context, clusterID string) (int, error)
	Create(ctx context.Context, c *AlertCondition) error
	// Update 改除建立人、建立时间以外的各项；返回是否找到
	Update(ctx context.Context, c *AlertCondition) (bool, error)
	// Delete 返回是否找到
	Delete(ctx context.Context, id string) (bool, error)

	// ListProgress 存着的判断进度（只有还有进度的条件）
	ListProgress(ctx context.Context) ([]*AlertConditionProgress, error)
	// ReplaceProgress 用这一轮的进度整体替换存着的（同一事务里先清空再写）
	ReplaceProgress(ctx context.Context, list []*AlertConditionProgress) error
}

// AlertConditionProgress 一条条件的判断进度（Master 重启后接着算）。时间为 nil = 没有在计
type AlertConditionProgress struct {
	ConditionID  string
	ClusterID    string
	Phase        string // idle / firing / recovering / attached
	BreachSince  *time.Time
	ClearSince   *time.Time
	RecoveringAt *time.Time
	IncidentID   string // 自己开的事件，或并进的那起
	Recurrence   int
	Occurrences  []time.Time // 建事件与每次复发的时刻
	Subject      string
	RootCause    string
	Severity     string
	EvaluatedAt  time.Time // 最近一轮判断的时刻（算停机多久）
	// DetectorKey / DetectorTarget 自带检测的进度（ConditionID 是拼出来的键，只当主键用）：哪一项、哪个域名；用户条件为空串
	DetectorKey    string
	DetectorTarget string
}

// AlertConditionDialect SQL 方言
type AlertConditionDialect interface {
	SelectAll(clusterID string) (query string, args []any)
	SelectByID(id string) (query string, args []any)
	Count(clusterID string) (query string, args []any)
	Insert(c *AlertCondition) (query string, args []any)
	Update(c *AlertCondition) (query string, args []any)
	Delete(id string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AlertCondition, error)

	SelectProgress() (query string, args []any)
	DeleteAllProgress() (query string, args []any)
	InsertProgress(p *AlertConditionProgress) (query string, args []any, err error)
	ScanProgress(rows *sql.Rows) (*AlertConditionProgress, error)
}
