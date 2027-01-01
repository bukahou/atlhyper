// aiops_incident_link.go 事件之间的归并关联，与被连带的对象。

package repo

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// SaveLink 写入或更新一条关联
func (r *aiopsIncidentRepo) SaveLink(ctx context.Context, link *database.AIOpsIncidentLink) error {
	query, args := r.dialect.SaveLink(link)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// UnlinkIncident 解除受影响事件的关联
func (r *aiopsIncidentRepo) UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error {
	query, args := r.dialect.UnlinkIncident(incidentID, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListActiveLinks 当前有效的关联
func (r *aiopsIncidentRepo) ListActiveLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error) {
	query, args := r.dialect.SelectActiveLinks(clusterID)
	return r.listLinks(ctx, query, args)
}

// ListEverLinks 曾经有过的关联（含已解除的）
func (r *aiopsIncidentRepo) ListEverLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error) {
	query, args := r.dialect.SelectEverLinks(clusterID)
	return r.listLinks(ctx, query, args)
}

func (r *aiopsIncidentRepo) listLinks(ctx context.Context, query string, args []any) ([]*database.AIOpsIncidentLink, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []*database.AIOpsIncidentLink{}
	for rows.Next() {
		link, err := r.dialect.ScanLink(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, link)
	}
	return result, rows.Err()
}

// UpsertImpact 记一个被连带的对象（各项取大）；已有 limit 个对象而它是新的时不插入，stored 为假
func (r *aiopsIncidentRepo) UpsertImpact(ctx context.Context, impact *database.AIOpsIncidentImpact, limit int) (bool, error) {
	query, args := r.dialect.UpsertImpact(impact, limit)
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MarkImpactChecked 记下这一类证据取到过
func (r *aiopsIncidentRepo) MarkImpactChecked(ctx context.Context, incidentID, source string, at time.Time) error {
	query, args := r.dialect.MarkImpactChecked(incidentID, source, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListImpacts 一起事件的被连带对象
func (r *aiopsIncidentRepo) ListImpacts(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentImpact, error) {
	query, args := r.dialect.SelectImpacts(incidentID)
	return r.listImpacts(ctx, query, args)
}

// ListActiveImpacts 还在进行的事件的被连带对象
func (r *aiopsIncidentRepo) ListActiveImpacts(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentImpact, error) {
	query, args := r.dialect.SelectActiveImpacts(clusterID)
	return r.listImpacts(ctx, query, args)
}

func (r *aiopsIncidentRepo) listImpacts(ctx context.Context, query string, args []any) ([]*database.AIOpsIncidentImpact, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []*database.AIOpsIncidentImpact{}
	for rows.Next() {
		impact, err := r.dialect.ScanImpact(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, impact)
	}
	return result, rows.Err()
}

// ListImpactChecks 取到过的证据类别
func (r *aiopsIncidentRepo) ListImpactChecks(ctx context.Context, incidentID string) ([]string, error) {
	query, args := r.dialect.SelectImpactChecks(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []string{}
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}
