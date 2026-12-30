package database

import (
	"context"
	"time"
)

// ServiceColor 一个服务在页面上是第几种颜色（serviceidentity 分好记下，之后不变）
type ServiceColor struct {
	ClusterID string
	// App 哪个应用；Service 去掉环境结尾的服务名（正式与开发里的同一个服务是一行）
	App, Service string
	// Color 1–7；0 = 七种用完了，灰的
	Color    int
	LastSeen time.Time
}

// ServiceColorRepository 服务的颜色
type ServiceColorRepository interface {
	List(ctx context.Context) ([]ServiceColor, error)
	// Upsert 一批，同一个（集群，应用，服务）整行替换；一个事务里写完
	Upsert(ctx context.Context, rows []ServiceColor) error
	Delete(ctx context.Context, rows []ServiceColor) error
}

// ServiceColorDialect 服务的颜色的 SQL 方言
type ServiceColorDialect interface {
	SelectAll() (query string, args []any)
	Upsert(row ServiceColor) (query string, args []any)
	Delete(row ServiceColor) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (ServiceColor, error)
}
