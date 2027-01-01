package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
)

// Verified 核对过的备份
type Verified struct {
	Dir      string   `json:"dir"`
	Manifest Manifest `json:"manifest"`
	// Newer 备份比这版程序新时说明新在哪（备份是好的，只是这版程序还原不了）；不新时为空
	Newer string `json:"newerThanProgram,omitempty"`
}

// Verify 核对一份备份：文件齐不齐、大小与校验和、库的完整性、表结构版本与说明里写的一样。
// 只读，不改备份目录。出错时返回 *Problem
func Verify(ctx context.Context, dir string, program Program) (Verified, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Verified{}, failure("解析路径", err)
	}
	manifest, err := readManifest(dir)
	if err != nil {
		return Verified{}, err
	}
	result := Verified{Dir: dir, Manifest: manifest, Newer: manifest.newerThan(program)}
	if manifest.FormatVersion > manifestVersion {
		return Verified{}, refuse(CodeBackupNewer, result.Newer+"，核对不了：用更新的版本")
	}
	for _, file := range manifest.Files {
		if err := verifyFile(ctx, filepath.Join(dir, file.Name), file); err != nil {
			return Verified{}, err
		}
	}
	return result, nil
}

// verifyFile path 处的库就是说明里写的那一份，而且完好
func verifyFile(ctx context.Context, path string, want ManifestFile) error {
	size, sum, err := digestFile(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return invalid("少了 "+path, nil)
	}
	if err != nil {
		return failure("读 "+path+" ", err)
	}
	if size != want.SizeBytes || sum != want.SHA256 {
		return invalid(fmt.Sprintf("%s 和备份时不一样了（大小 %d 字节，备份时 %d；校验和 %s，备份时 %s）", path, size, want.SizeBytes, sum, want.SHA256), nil)
	}
	version, err := sqlitefile.InspectStandalone(ctx, path)
	if errors.Is(err, sqlitefile.ErrDamaged) {
		return invalid(path+" 坏了", err)
	}
	if err != nil {
		return failure("核对 "+path+" ", err)
	}
	if version != want.SchemaVersion {
		return invalid(fmt.Sprintf("%s 的表结构版本是 %d，说明里写的是 %d", path, version, want.SchemaVersion), nil)
	}
	return nil
}
