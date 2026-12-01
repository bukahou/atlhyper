package database

import (
	"context"
	"time"
)

// Profile 一次剖析的结果。树是 gzip 后的 JSON（体积大，列表不取）；「占得最多的」与结论是 JSON
type Profile struct {
	ID          string
	ClusterID   string
	Namespace   string
	Service     string
	Pod         string
	Kind        string // cpu / heap / goroutine
	Seconds     int
	RequestedBy string // 用户名，或 plan:<方案编号>
	CapturedAt  time.Time
	TreeGz      []byte
	TopJSON     string
	SizeBytes   int
}

// ProfileRepository 剖析结果
type ProfileRepository interface {
	Create(ctx context.Context, p *Profile) error
	// Get 不存在时返回 (nil, nil)
	Get(ctx context.Context, id string) (*Profile, error)
	// ListByService 一个服务的剖析，新的在前，不带树（TreeGz 为空）
	ListByService(ctx context.Context, clusterID, namespace, service string, limit int) ([]*Profile, error)
	// DeleteBefore 删除抓取时间早于 before 的，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// ProfileDialect SQL 方言
type ProfileDialect interface {
	Insert(p *Profile) (query string, args []any)
	SelectByID(id string) (query string, args []any)
	SelectByService(clusterID, namespace, service string, limit int) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanFull(row interface{ Scan(...any) error }) (*Profile, error)
	ScanSummary(row interface{ Scan(...any) error }) (*Profile, error)
}
