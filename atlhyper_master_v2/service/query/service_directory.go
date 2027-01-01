package query

import (
	"context"

	"AtlHyper/atlhyper_master/services/serviceidentity"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// ServiceColorReader 记下的服务颜色（serviceidentity.Colors 满足）
type ServiceColorReader interface {
	Of(clusterID string) map[serviceidentity.ColorKey]int
}

// maxOpenIncidents 数没好的事件时最多看几起
const maxOpenIncidents = 200

// GetServiceDirectory 这个集群里见过的服务的身份与环境；还没有快照时返回 (nil, nil)
func (q *ServicesQuery) GetServiceDirectory(ctx context.Context, clusterID string) (*model.ServiceDirectoryView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	out := serviceidentity.Directory(snap, q.colorsOf(clusterID))
	if q.aiopsEngine == nil {
		return out, nil
	}
	open, _, err := q.aiopsEngine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Phase: aiops.PhaseActive, Grouped: true, Expected: aiops.ExpectedExclude, Limit: maxOpenIncidents})
	if err != nil {
		return nil, err // 不当成「哪个环境都没有事件」
	}
	count := map[string]int{}
	for _, g := range envGroupsOfIncidents(serviceidentity.NewEnvIndex(serviceidentity.SeenIn(snap)), open) {
		count[g]++
	}
	for i := range out.Environments {
		out.Environments[i].OpenIncidents = count[out.Environments[i].Group]
	}
	return out, nil
}

func (q *ServicesQuery) colorsOf(clusterID string) map[serviceidentity.ColorKey]int {
	if q.colors == nil {
		return nil
	}
	return q.colors.Of(clusterID)
}

// IncidentEnvGroups 每起事件属于哪一组环境（事件编号 → 组）；节点这类不分环境的不在里面
func (q *ServicesQuery) IncidentEnvGroups(_ context.Context, clusterID string, list []*aiops.Incident) (map[string]string, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	return envGroupsOfIncidents(serviceidentity.NewEnvIndex(serviceidentity.SeenIn(snap)), list), nil
}

func envGroupsOfIncidents(index serviceidentity.EnvIndex, list []*aiops.Incident) map[string]string {
	out := make(map[string]string, len(list))
	for _, inc := range list {
		if g := index.OfIncident(inc); g != "" {
			out[inc.ID] = g
		}
	}
	return out
}
