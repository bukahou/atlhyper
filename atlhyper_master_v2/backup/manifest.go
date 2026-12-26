package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
)

// ManifestName 备份目录里那份说明的文件名
const ManifestName = "manifest.json"

const (
	manifestFormat = "atlhyper-backup"
	// manifestVersion 说明文件与目录的格式版本；格式变了就加，旧程序据此认出读不了的备份
	manifestVersion = 1
)

// Role 是哪个库
type Role string

const (
	RoleMain    Role = "main"
	RoleJournal Role = "recurrence-journal"
)

// roles 全部的库，主库在前
var roles = []Role{RoleMain, RoleJournal}

// backupFileName 这个库在备份目录里的文件名（与主库配置成什么名字无关）
func backupFileName(role Role) string {
	if role == RoleMain {
		return "master.db"
	}
	return recurjournal.FileName
}

// Manifest 备份的说明
type Manifest struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"formatVersion"`
	// TakenAt 两个库的内容都是这一刻的（UTC，RFC 3339）
	TakenAt        string         `json:"takenAt"`
	ProgramVersion string         `json:"programVersion"`
	ProgramCommit  string         `json:"programCommit"`
	Files          []ManifestFile `json:"files"`
}

// ManifestFile 备份里的一个库
type ManifestFile struct {
	Role          Role   `json:"role"`
	Name          string `json:"name"`
	SizeBytes     int64  `json:"sizeBytes"`
	SHA256        string `json:"sha256"`
	SchemaVersion int64  `json:"schemaVersion"`
}

func newManifest(takenAt time.Time, program Program, files []ManifestFile) Manifest {
	return Manifest{Format: manifestFormat, FormatVersion: manifestVersion, TakenAt: database.Stamp(takenAt),
		ProgramVersion: program.Version, ProgramCommit: program.Commit, Files: files}
}

func (m Manifest) write(dir string) error {
	content, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileSynced(filepath.Join(dir, ManifestName), append(content, '\n'))
}

// TotalBytes 各个库合计多大
func (m Manifest) TotalBytes() int64 {
	var total int64
	for _, file := range m.Files {
		total += file.SizeBytes
	}
	return total
}

// newerThan 备份比 program 新时说明新在哪；不新时为空
func (m Manifest) newerThan(program Program) string {
	if m.FormatVersion > manifestVersion {
		return fmt.Sprintf("备份的格式版本 %d，这版程序只认到 %d", m.FormatVersion, manifestVersion)
	}
	for _, file := range m.Files {
		if known := program.SchemaVersions[file.Role]; file.SchemaVersion > known {
			return fmt.Sprintf("备份里 %s 的表结构版本 %d，这版程序只认到 %d", file.Name, file.SchemaVersion, known)
		}
	}
	return ""
}

// readManifest 读说明并核对它自己说得通；格式比程序新的只读得出版本，不再往下核对
func readManifest(dir string) (Manifest, error) {
	content, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, invalid(fmt.Sprintf("%s 不是一份完整的备份：里面没有 %s", dir, ManifestName), nil)
	}
	if err != nil {
		return Manifest{}, failure("读 "+ManifestName, err)
	}
	var m Manifest
	if err := json.Unmarshal(content, &m); err != nil {
		return Manifest{}, invalid(ManifestName+" 读不出来", err)
	}
	if m.Format != manifestFormat || m.FormatVersion < 1 {
		return Manifest{}, invalid(ManifestName+" 不是 AtlHyper 备份的说明", nil)
	}
	if m.FormatVersion > manifestVersion {
		return m, nil
	}
	return m, m.validate()
}

// validate 主库恰好一份、复发日志库至多一份，文件名是固定的那几个（还原时按名字取文件，不认别的路径）
func (m Manifest) validate() error {
	if _, err := time.Parse(time.RFC3339, m.TakenAt); err != nil {
		return invalid(ManifestName+" 里的时刻读不出来", err)
	}
	seen := map[Role]bool{}
	for _, file := range m.Files {
		if file.Role != RoleMain && file.Role != RoleJournal || seen[file.Role] || file.Name != backupFileName(file.Role) {
			return invalid(fmt.Sprintf("%s 里的文件清单不对：%s（%s）", ManifestName, file.Name, file.Role), nil)
		}
		seen[file.Role] = true
	}
	if !seen[RoleMain] {
		return invalid(ManifestName+" 里没有主库", nil)
	}
	return nil
}

func invalid(message string, err error) *Problem {
	return &Problem{Code: CodeBackupInvalid, Message: message, Err: err}
}
