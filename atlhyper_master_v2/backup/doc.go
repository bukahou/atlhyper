// Package backup 主控数据的备份与还原：主库与它旁边的复发日志库，主控落盘的只有这两个库。
//
//   - Take（take.go）：主控开着也能做，得到一个备份目录，两个库是同一时刻的
//   - Verify（verify.go）：核对一份备份完不完整、是哪个版本的
//   - KeepBeforeUpgrade（before_upgrade.go）：主控启动时要升级表结构之前自动做一份，放在数据目录里，只留最近两份
//   - Restore（restore.go）：主控停着时做，原来的库挪到旁边留着，中途失败退回原样
//
// 备份目录里是两个单文件的库和一份说明（manifest.go）。复制库文件的做法在 database/sqlite/sqlitefile；
// 命令行（参数、输出、退出码）在 command 子包
package backup

import (
	"fmt"
	"path/filepath"

	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/logger"
)

var log = logger.Module("Backup")

// 备份里有什么，对外的说明（命令行原样输出）
const (
	SensitiveNote = "这里有敏感内容：加密过的凭据和密码的哈希。目录只有当前用户能读，拷到别处时也要管好"
	KeyNote       = "加密密钥（MASTER_ENCRYPTION_KEY）不在备份里，要另外保管：没有它，备份里的凭据解不开"
)

// Program 正在运行的这版程序：自己的版本，和认得的最新表结构版本
type Program struct {
	Version string
	Commit  string
	// SchemaVersions 每个库认得的最新表结构版本；比它新的备份不能还原
	SchemaVersions map[Role]int64
}

// CurrentProgram 这个二进制自己
func CurrentProgram() (Program, error) {
	mainVersion, err := sqlite.CodeSchemaVersion()
	if err != nil {
		return Program{}, fmt.Errorf("读主库的表结构迁移: %w", err)
	}
	journalVersion, err := recurjournal.CodeSchemaVersion()
	if err != nil {
		return Program{}, fmt.Errorf("读复发日志库的表结构迁移: %w", err)
	}
	return Program{
		Version:        buildinfo.Version(),
		Commit:         buildinfo.Commit(),
		SchemaVersions: map[Role]int64{RoleMain: mainVersion, RoleJournal: journalVersion},
	}, nil
}

// dataFiles 主控的数据目录里归主控的文件
type dataFiles struct {
	dir  string
	main string // 主库文件名；复发日志库的名字固定
}

func dataFilesOf(databasePath string) dataFiles {
	return dataFiles{dir: filepath.Dir(databasePath), main: filepath.Base(databasePath)}
}

// name 这个库在数据目录里的文件名
func (d dataFiles) name(role Role) string {
	if role == RoleMain {
		return d.main
	}
	return recurjournal.FileName
}

func (d dataFiles) path(role Role) string {
	return filepath.Join(d.dir, d.name(role))
}

// owned 全部归主控的文件名：两个库，和 SQLite 放在它们旁边的附属文件。
// 换库时附属文件要跟着主文件走：新的主文件配上旧的 -wal，库会损坏
func (d dataFiles) owned() []string {
	var names []string
	for _, role := range roles {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			names = append(names, d.name(role)+suffix)
		}
	}
	return names
}
