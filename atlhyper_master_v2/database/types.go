// atlhyper_master_v2/database/types.go
// Database 模型定义
// 包含: 所有数据库模型 struct
package database

import "time"

// Setting 系统设置
type Setting struct {
	Key         string
	Value       string // JSON
	Description string
	UpdatedAt   time.Time
	UpdatedBy   int64
}
