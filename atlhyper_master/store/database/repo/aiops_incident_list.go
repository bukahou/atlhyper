// aiops_incident_list.go 事件列表：按条件列出与计数，按实体列出。

package repo

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// List 按条件查询事件列表
func (r *aiopsIncidentRepo) List(ctx context.Context, opts database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	query, args := r.dialect.SelectIncidents(opts)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanIncident, query, args...)
}

// Count 按条件统计事件数量
func (r *aiopsIncidentRepo) Count(ctx context.Context, opts database.AIOpsIncidentQueryOpts) (int, error) {
	query, args := r.dialect.CountIncidents(opts)
	return countRows[int](ctx, r.db, query, args...)
}

// ListByEntity 查询某个集群里与指定实体相关的事件：主体是其中一个键，或成员实体里有其中一个键
// （几个键 = 同一个实体的几种写法，如服务实体键带环境时加上去掉环境的旧键）；没有键时为空
func (r *aiopsIncidentRepo) ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*database.AIOpsIncident, error) {
	if len(entityKeys) == 0 {
		return nil, nil
	}
	query, args := r.dialect.SelectIncidentsByEntity(clusterID, entityKeys, since)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanIncident, query, args...)
}
