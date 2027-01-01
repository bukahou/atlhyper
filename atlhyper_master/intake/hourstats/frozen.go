// frozen.go 过了 ClickHouse 保留期的小时照当时存的留着：服务、机器、网址要留得比 ClickHouse 久，⛔ 不照剩下的那几行重算。

package hourstats

import (
	"slices"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// longParts 留得比 ClickHouse 久的几份。其余的（接口、调用、日志）跟着 ClickHouse 走：接口与调用多得多，久了占地方
var longParts = []string{apm.HourPartServices, history.PartMachines, history.PartSites}

// frozen 存着的这一小时不该照现在的 n 行重算。
// 过期只会让 ClickHouse 里的行变少、晚到只会变多，所以比存的时候少就是过期了（不必知道 Station 留几天）；取法的版本不管新旧都一样
func (s *Service) frozen(clusterID, part string, hour, n int64) bool {
	if !slices.Contains(longParts, part) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.index[clusterID][part][hour]
	return ok && st.sourceRows > n
}

// withoutFrozen 去掉不该换掉的那几行
func (s *Service) withoutFrozen(rows []database.HourStatsRow) []database.HourStatsRow {
	return slices.DeleteFunc(rows, func(r database.HourStatsRow) bool {
		return s.frozen(r.ClusterID, r.Part, r.Hour.Unix(), r.SourceRows)
	})
}
