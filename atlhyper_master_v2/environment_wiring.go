package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/store/database"
)

// newEnvironmentCheck 环境体检：从快照、各样数据的新鲜度与探测结果判
func newEnvironmentCheck(db *database.DB, store datahub.Store, freshness envcheck.Freshness, probes envcheck.Probes, outside *machines.Service) *envcheck.Service {
	return envcheck.NewEnvironmentService(envcheck.Sources{Store: store, Freshness: freshness, Probes: probes, Dismissals: db.EnvironmentDismissal, Machines: machineCounter{outside}}, nil)
}

type machineCounter struct{ outside *machines.Service }

func (c machineCounter) CountForEnvironment(clusterID string) envcheck.Machines {
	list := c.outside.List(clusterID)
	out := envcheck.Machines{Total: len(list)}
	for _, m := range list {
		switch {
		case m.LastSeenAt.IsZero():
			out.Waiting++
		case !m.SilentSince.IsZero() && !m.SometimesOff:
			out.Silent = append(out.Silent, m.Name)
		}
		if m.CollectsLogs() {
			out.Logs++
		}
		if _, _, seen := c.outside.Containers(m); seen {
			out.Docker++
		}
		if m.Unreadable() {
			out.Unread = append(out.Unread, m.Name)
		}
		if c.outside.LogDrop(m) != nil {
			out.Dropped = append(out.Dropped, m.Name)
		}
	}
	return out
}
