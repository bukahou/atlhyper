package database

import (
	"context"
	"errors"
	"time"
)

// EntryComponent 入口路径上声明的一个共用组件（一个工作负载）
type EntryComponent struct {
	ID        int64
	ClusterID string
	Namespace string
	Kind      string // Deployment / DaemonSet / StatefulSet（取值由 model.EntryComponentKinds 校验）
	Name      string
	Note      string
	CreatedBy string
	CreatedAt time.Time
}

// EntryComponentRepository 每个集群的「入口路径上的共用组件」清单
type EntryComponentRepository interface {
	// List 这个集群声明的全部（按命名空间、种类、名字排）；没有为空切片
	List(ctx context.Context, clusterID string) ([]*EntryComponent, error)
	// Create 加一项，返回编号；同一项已有时 ErrEntryComponentExists，这个集群已有 max 项时 ErrEntryComponentLimit
	Create(ctx context.Context, c *EntryComponent, max int) (int64, error)
	// Delete 删这个集群的一项；没有这一项为 false
	Delete(ctx context.Context, clusterID string, id int64) (bool, error)
}

// EntryComponentDialect SQL 方言
type EntryComponentDialect interface {
	SelectByCluster(clusterID string) (query string, args []any)
	CountByCluster(clusterID string) (query string, args []any)
	Exists(c *EntryComponent) (query string, args []any)
	Insert(c *EntryComponent) (query string, args []any)
	Delete(clusterID string, id int64) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*EntryComponent, error)
}

// 调用方按类型判断（⛔ 不比较文案）
var (
	ErrEntryComponentExists = errors.New("这一项已经声明过")
	ErrEntryComponentLimit  = errors.New("声明的条数已到上限")
)
