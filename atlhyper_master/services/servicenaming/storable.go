package servicenaming

import (
	"strings"

	"AtlHyper/model/apm"
)

// nameShown 提醒里写名字开头的多少个字节
const nameShown = 40

// Names 库里当键用的几个名字，都由应用自己报、可以任意长；没有的留空
type Names struct{ Cluster, Namespace, Service, Environment string }

// Storable 去掉有名字太长、存不进库的那几条，各留一条提醒（what 是存不进的东西与后果）：一条存不进，同一批都会退回。
// 去掉的由调用方照样当作写过，不会每次都提醒；内存里一直认得
func Storable[T any](rows []T, what string, namesOf func(T) Names) []T {
	kept := make([]T, 0, len(rows))
	for _, row := range rows {
		names := namesOf(row)
		name, limit := names.tooLong()
		if name == "" {
			kept = append(kept, row)
			continue
		}
		log.Warn("名字太长，"+what, "clusterID", names.Cluster, "length", len(name), "limit", limit, "startsWith", strings.ToValidUTF8(name[:nameShown], ""))
	}
	return kept
}

// tooLong 太长的那一个与它的上限；都不长时为空串
func (n Names) tooLong() (name string, limit int) {
	switch {
	case len(n.Service) > apm.MaxServiceNameLen:
		return n.Service, apm.MaxServiceNameLen
	case len(n.Namespace) > apm.MaxServiceNameLen:
		return n.Namespace, apm.MaxServiceNameLen
	case len(n.Environment) > apm.MaxEnvironmentNameLen:
		return n.Environment, apm.MaxEnvironmentNameLen
	}
	return "", 0
}
