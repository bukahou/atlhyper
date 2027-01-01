// aiops_incident_records.go 事件名下逐条记下的：受影响的实体、时间线、证据信号。

package repo

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// AddEntity 添加受影响实体
func (r *aiopsIncidentRepo) AddEntity(ctx context.Context, entity *database.AIOpsIncidentEntity) error {
	query, args := r.dialect.InsertEntity(entity)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetEntities 查询事件关联的实体
func (r *aiopsIncidentRepo) GetEntities(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentEntity, error) {
	query, args := r.dialect.SelectEntities(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*database.AIOpsIncidentEntity
	for rows.Next() {
		e, err := r.dialect.ScanEntity(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// AddTimeline 添加时间线事件
func (r *aiopsIncidentRepo) AddTimeline(ctx context.Context, entry *database.AIOpsIncidentTimeline) error {
	query, args := r.dialect.InsertTimeline(entry)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetTimeline 查询事件时间线
func (r *aiopsIncidentRepo) GetTimeline(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentTimeline, error) {
	query, args := r.dialect.SelectTimeline(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*database.AIOpsIncidentTimeline
	for rows.Next() {
		t, err := r.dialect.ScanTimeline(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

// UpsertSignal 累计一条信号记录
func (r *aiopsIncidentRepo) UpsertSignal(ctx context.Context, signal *database.AIOpsIncidentSignal) error {
	query, args := r.dialect.UpsertSignal(signal)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetSignals 某个事件的全部信号记录（最高分从高到低）
func (r *aiopsIncidentRepo) GetSignals(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentSignal, error) {
	query, args := r.dialect.SelectSignals(incidentID)
	return r.signals(ctx, query, args)
}

func (r *aiopsIncidentRepo) signals(ctx context.Context, query string, args []any) ([]*database.AIOpsIncidentSignal, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []*database.AIOpsIncidentSignal{}
	for rows.Next() {
		signal, err := r.dialect.ScanSignal(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, signal)
	}
	return result, rows.Err()
}
