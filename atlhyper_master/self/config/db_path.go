package config

import (
	"errors"
	"io/fs"
	"os"
)

// DefaultDBPath 不配 MASTER_DB_PATH 时的库路径（与 types.go 里 Database.Path 的默认值一致）：
// 相对工作目录，在主控镜像里（工作目录 /app）即镜像建好、供挂卷的 /app/data
const DefaultDBPath = "data/master.db"

// legacyDefaultDBPath 旧版本的默认库路径（在镜像里不在挂卷的目录下）
const legacyDefaultDBPath = "atlhyper_master_v2/database/sqlite/data/master.db"

// ResolveDBPath 实际打开的库路径。显式配了路径的照用；用默认路径时，新位置没有库而旧的默认位置有，
// 沿用旧位置（legacy=true，由调用方提示挪过去）：不悄悄在新位置建一个空库
func ResolveDBPath(configured string) (path string, legacy bool) {
	if configured != DefaultDBPath || fileExists(DefaultDBPath) || !fileExists(legacyDefaultDBPath) {
		return configured, false
	}
	return legacyDefaultDBPath, true
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
