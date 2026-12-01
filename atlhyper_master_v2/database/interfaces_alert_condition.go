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
}
