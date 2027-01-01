package database

import (
	"context"
	"time"
)

// Profile 一次剖析的结果。树是 gzip 后的 JSON（体积大，列表不取）；「占得最多的」与结论是 JSON
type Profile struct {
	ID        string
	ClusterID string
	Namespace string
	Service   string
	// Env 抓的是哪个环境的服务（空串 = 没报环境）；nil = 加环境之前抓的，不知道是哪个环境
	Env         *string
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
	// ListByService 一个服务的剖析，新的在前，不带树（TreeGz 为空）。env 为 nil 时不分环境；给了时只列这个环境的，
	// 加上不知道环境的（加环境之前抓的）
	ListByService(ctx context.Context, clusterID, namespace, service string, env *string, limit int) ([]*Profile, error)
	// GetByRequester 某个要求者（如 plan:<方案编号>）最近一次的剖析，不带树；没有时返回 (nil, nil)
	GetByRequester(ctx context.Context, requestedBy string) (*Profile, error)
	// DeleteBefore 删除抓取时间早于 before 的，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// ProfileDialect SQL 方言
type ProfileDialect interface {
	Insert(p *Profile) (query string, args []any)
	SelectByID(id string) (query string, args []any)
	SelectByService(clusterID, namespace, service string, env *string, limit int) (query string, args []any)
	SelectByRequester(requestedBy string) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanFull(row interface{ Scan(...any) error }) (*Profile, error)
	ScanSummary(row interface{ Scan(...any) error }) (*Profile, error)
}
