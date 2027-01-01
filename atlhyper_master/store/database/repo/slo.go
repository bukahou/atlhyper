// SLORepository 实现（目标配置 + 路由映射）
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type sloRepo struct {
	db      *sql.DB
	dialect database.SLODialect
}

func newSLORepo(db *sql.DB, dialect database.SLODialect) *sloRepo {
	return &sloRepo{db: db, dialect: dialect}
}

// ==================== Targets ====================

func (r *sloRepo) GetTargets(ctx context.Context, clusterID string) ([]*database.SLOTarget, error) {
	query, args := r.dialect.SelectTargets(clusterID)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanTarget, query, args...)
}

func (r *sloRepo) UpsertTarget(ctx context.Context, t *database.SLOTarget) error {
	query, args := r.dialect.UpsertTarget(t)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if t.ID == 0 {
		id, _ := result.LastInsertId()
		t.ID = id
	}
	return nil
}

// ==================== Route Mapping ====================

func (r *sloRepo) UpsertRouteMapping(ctx context.Context, m *database.SLORouteMapping) error {
	query, args := r.dialect.UpsertRouteMapping(m)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if m.ID == 0 {
		id, _ := result.LastInsertId()
		m.ID = id
	}
	return nil
}

func (r *sloRepo) GetRouteMappingByServiceKey(ctx context.Context, clusterID, serviceKey string) (*database.SLORouteMapping, error) {
	query, args := r.dialect.SelectRouteMappingByServiceKey(clusterID, serviceKey)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if rows.Next() {
		return r.dialect.ScanRouteMapping(rows)
	}
	return nil, nil
}

func (r *sloRepo) GetRouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*database.SLORouteMapping, error) {
	query, args := r.dialect.SelectRouteMappingsByDomain(clusterID, domain)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRouteMapping, query, args...)
}

func (r *sloRepo) GetAllRouteMappings(ctx context.Context, clusterID string) ([]*database.SLORouteMapping, error) {
	query, args := r.dialect.SelectAllRouteMappings(clusterID)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRouteMapping, query, args...)
}

func (r *sloRepo) GetAllDomains(ctx context.Context, clusterID string) ([]string, error) {
	query, args := r.dialect.SelectAllDomains(clusterID)
	return queryRowsOrNil(ctx, r.db, scanValue[string], query, args...)
}

func (r *sloRepo) DeleteRouteMapping(ctx context.Context, clusterID, domain, pathPrefix, serviceKey string) error {
	query, args := r.dialect.DeleteRouteMapping(clusterID, domain, pathPrefix, serviceKey)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

var _ database.SLORepository = (*sloRepo)(nil)
