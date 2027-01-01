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
	sinceStr := database.Stamp(since)

	// 总事件数
	var totalIncidents int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?`+notExpected,
		clusterID, sinceStr).Scan(&totalIncidents)
	if err != nil {
		return nil, fmt.Errorf("统计总事件数失败: %w", err)
	}

	// 活跃事件数：仍在异常中的（警告 / 事件中）。恢复观察中的事件问题已经消失，不算活跃
	var activeIncidents int
	err = r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state IN ('warning', 'incident')`+notExpected,
		clusterID, sinceStr).Scan(&activeIncidents)
	if err != nil {
		return nil, fmt.Errorf("统计活跃事件数失败: %w", err)
	}

	// 平均修复时间（MTTR），仅计算已解决的事件；失联关闭的（stale）、人认作新的平时的（new_usual）不算恢复，与 aiops.RecoveryOf 同一判断
	var mttr sql.NullFloat64
	err = r.db.QueryRowContext(ctx,
		`SELECT AVG(duration_s) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state = 'stable' AND duration_s > 0 AND close_reason NOT IN ('stale', 'new_usual')`+notExpected,
		clusterID, sinceStr).Scan(&mttr)
	if err != nil {
		return nil, fmt.Errorf("统计 MTTR 失败: %w", err)
	}

	// 复发事件数
	var recurringCount int
	err = r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND recurrence > 0`+notExpected,
		clusterID, sinceStr).Scan(&recurringCount)
	if err != nil {
		return nil, fmt.Errorf("统计复发事件数失败: %w", err)
	}

	// 按严重程度分组统计
	bySeverity := make(map[string]int)
	sevRows, err := r.db.QueryContext(ctx,
		`SELECT severity, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?`+notExpected+` GROUP BY severity`,
		clusterID, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("按严重程度统计失败: %w", err)
	}
	defer sevRows.Close()
	for sevRows.Next() {
		var sev string
		var cnt int
		if err := sevRows.Scan(&sev, &cnt); err != nil {
			return nil, err
		}
		bySeverity[sev] = cnt
	}
	if err := sevRows.Err(); err != nil {
		return nil, err
	}

	// 按状态分组统计
	byState := make(map[string]int)
	stateRows, err := r.db.QueryContext(ctx,
		`SELECT state, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?`+notExpected+` GROUP BY state`,
		clusterID, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("按状态统计失败: %w", err)
	}
	defer stateRows.Close()
	for stateRows.Next() {
		var st string
		var cnt int
		if err := stateRows.Scan(&st, &cnt); err != nil {
			return nil, err
		}
		byState[st] = cnt
	}
	if err := stateRows.Err(); err != nil {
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
	sinceStr := database.Stamp(since)
	rows, err := r.db.QueryContext(ctx,
		`SELECT subject, COUNT(*) as cnt FROM aiops_incidents
		WHERE cluster_id = ? AND started_at >= ? AND subject != ''`+notExpected+`
		GROUP BY subject ORDER BY cnt DESC LIMIT ?`,
		clusterID, sinceStr, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []database.AIOpsRootCauseCount
	for rows.Next() {
		var rc database.AIOpsRootCauseCount
		if err := rows.Scan(&rc.EntityKey, &rc.Count); err != nil {
			return nil, err
		}
		result = append(result, rc)
	}
	return result, rows.Err()
}
