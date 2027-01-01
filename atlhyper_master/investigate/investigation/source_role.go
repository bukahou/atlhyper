package investigation

import (
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/store/database"
)

// withSourceRole 成员的角色按源头的判断写（incident.Source，与事件页、故障链同一个）：源头为 root_cause，原来的 root_cause 不是源头时改成 affected。
// 返回副本，不改传进来的成员
func withSourceRole(entities []*database.AIOpsIncidentEntity, rootCause string, signals []*database.AIOpsIncidentSignal) []*database.AIOpsIncidentEntity {
	members := make(map[string]bool, len(entities))
	for _, e := range entities {
		members[e.EntityKey] = true
	}
	source := incident.Source(rootCause, incident.SignalOnsets(signals, members))
	out := make([]*database.AIOpsIncidentEntity, len(entities))
	for i, e := range entities {
		c := *e
		switch {
		case c.EntityKey == source:
			c.Role = "root_cause"
		case c.Role == "root_cause":
			c.Role = "affected"
		}
		out[i] = &c
	}
	return out
}
