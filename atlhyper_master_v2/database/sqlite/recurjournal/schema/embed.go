// Package schema 复发日志库（主库旁边另一个 SQLite 文件）的表结构迁移（goose）。
//
// 与主库的迁移分开编号、分开记版本（版本表在日志库自己的文件里）；规矩与主库相同：
// 文件名 NNNNN_说明.sql，版本号只增不改；已发布的迁移 ⛔ 不再修改，改表一律新增一个文件。
package schema

import "embed"

// FS 全部迁移文件
//
//go:embed *.sql
var FS embed.FS
