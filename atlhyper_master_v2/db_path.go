package atlhyper_master_v2

import "AtlHyper/atlhyper_master/self/config"

// resolveDBPath 实际打开的主库路径；用默认路径而库还在旧的默认位置时沿用旧位置，并提示挪过去
func resolveDBPath(configured string) string {
	path, legacy := config.ResolveDBPath(configured)
	if legacy {
		log.Warn("库还在旧版本的默认位置，新的默认位置没有库：先沿用旧位置。请用 MASTER_DB_PATH 指向它，或停机后把库连同 -wal、-shm 与复发日志库挪到新位置",
			"path", path, "newDefault", config.DefaultDBPath)
	}
	return path
}
