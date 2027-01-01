// aiops_incident_stats.go 事件统计：个数、平均时长、复发、各严重度与状态，最常见的根因。

package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// GetIncidentStats 获取事件统计信息
func (r *aiopsIncidentRepo) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) (*database.AIOpsIncidentStatsRaw, error) {
	// 总事件数
	var totalIncidents int
	query, args := r.dialect.CountSince(clusterID, since)
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&totalIncidents)
	if err != nil {
		return nil, fmt.Errorf("统计总事件数失败: %w", err)
	}

	// 活跃事件数
	var activeIncidents int
	query, args = r.dialect.CountActiveSince(clusterID, since)
	err = r.db.QueryRowContext(ctx, query, args...).Scan(&activeIncidents)
	if err != nil {
		return nil, fmt.Errorf("统计活跃事件数失败: %w", err)
	}

	// 平均修复时间（MTTR），仅计算已解决的事件
	var mttr sql.NullFloat64
	query, args = r.dialect.AverageDurationSince(clusterID, since)
	err = r.db.QueryRowContext(ctx, query, args...).Scan(&mttr)
	if err != nil {
		return nil, fmt.Errorf("统计 MTTR 失败: %w", err)
	}

	// 复发事件数
	var recurringCount int
	query, args = r.dialect.CountRecurringSince(clusterID, since)
	err = r.db.QueryRowContext(ctx, query, args...).Scan(&recurringCount)
	if err != nil {
		return nil, fmt.Errorf("统计复发事件数失败: %w", err)
	}

	// 按严重程度分组统计
	query, args = r.dialect.CountBySeveritySince(clusterID, since)
	sevRows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("按严重程度统计失败: %w", err)
	}
	bySeverity, err := collectMap(sevRows, scanPair[string, int])
	if err != nil {
		return nil, err
	}

	// 按状态分组统计
	query, args = r.dialect.CountByStateSince(clusterID, since)
	stateRows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("按状态统计失败: %w", err)
	}
	byState, err := collectMap(stateRows, scanPair[string, int])
	if err != nil {
		return nil, err
	}

	mttrVal := 0.0
	if mttr.Valid {
		mttrVal = mttr.Float64
	}

	return &database.AIOpsIncidentStatsRaw{
		TotalIncidents:  totalIncidents,
		ActiveIncidents: activeIncidents,
		MTTR:            mttrVal,
		RecurringCount:  recurringCount,
		BySeverity:      bySeverity,
		ByState:         byState,
	}, nil
}

// TopRootCauses 出事件最多的主体。
// 按主体而不是领头实体分组：Pod 重建会换名字，按 Pod 分组会把同一个工作负载拆散
func (r *aiopsIncidentRepo) TopRootCauses(ctx context.Context, clusterID string, since time.Time, limit int) ([]database.AIOpsRootCauseCount, error) {
	scan := func(rows *sql.Rows) (rc database.AIOpsRootCauseCount, err error) {
		err = rows.Scan(&rc.EntityKey, &rc.Count)
		return rc, err
	}
	query, args := r.dialect.SelectTopSubjects(clusterID, since, limit)
	return queryRowsOrNil(ctx, r.db, scan, query, args...)
}
