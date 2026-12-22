// atlhyper_master_v2/database/types.go
// Database 模型定义：系统设置；其余各领域的模型在 types_*.go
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
