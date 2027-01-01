package investigation

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// probeHostsOf 开立这起事件的外部探测类检测、条件盯的域名（与故障链认入口事件同一个口径）
func probeHostsOf(inc *database.AIOpsIncident, target *model.ConditionTargetView) []string {
	var hosts []string
	if inc.Source == database.IncidentSourceDetector && inc.DetectorTarget != "" {
		hosts = append(hosts, inc.DetectorTarget)
	}
	if target != nil && target.Kind == model.ConditionTargetHost && target.Name != "" && !slices.Contains(hosts, target.Name) {
		hosts = append(hosts, target.Name)
	}
	return hosts
}
