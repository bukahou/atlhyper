package database

import (
	"context"
	"time"
)

// MCPRequestRepository 外部程序发来、等成员点允许的连接请求。表（idp_mcp_requests）是身份内核的，每一行由内核写、由内核读；
// 这里只数有几个、清过期的
type MCPRequestRepository interface {
	// Count 一共几个，其中到 now 已经过期的几个
	Count(ctx context.Context, now time.Time) (all, expired int, err error)
	// DeleteExpired 清掉到 now 已经过期的
	DeleteExpired(ctx context.Context, now time.Time) error
}

// MCPRequestDialect 连接请求的 SQL 方言；列的类型与写法是内核定的（expires_at 是 Unix 秒）
type MCPRequestDialect interface {
	// Count 一行两列：一共几个、到 now 已经过期的几个
	Count(now time.Time) (query string, args []any)
	DeleteExpired(now time.Time) (query string, args []any)
}
