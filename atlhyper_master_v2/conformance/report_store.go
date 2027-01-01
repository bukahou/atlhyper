package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
)

// saveTimeout 存一份结果的上限（在后台存，不拖住快照写入）
const saveTimeout = 10 * time.Second

// ReportStore 体检结果存在哪（database.ConformanceReportRepository 满足）
type ReportStore interface {
	Save(ctx context.Context, r *database.ConformanceReport) error
	List(ctx context.Context) ([]*database.ConformanceReport, error)
}

// WithStore 收到完整结果时存一份，重启后用 Restore 读回来；不接时只在内存里
func (m *Memory) WithStore(s ReportStore) *Memory {
	m.store = s
	return m
}

// Restore 主控启动、开始收快照之前调一次：把各集群上一次的完整结果读回来。
// 之后的快照只带时刻与摘要时就能补成完整的，不必等 Agent 下一次带完整结果（最久 apm.ConformanceResend）。
// 一行读不出来只丢那一行
func (m *Memory) Restore(ctx context.Context) error {
	if m.store == nil {
		return nil
	}
	rows, err := m.store.List(ctx)
	if err != nil {
		return fmt.Errorf("读回接入体检的结果: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range rows {
		report := &apm.ConformanceReport{}
		if err := json.Unmarshal([]byte(row.ReportJSON), report); err != nil || !report.Full {
			log.Warn("存着的接入体检结果读不出来，等 Station 下一次带", "cluster", row.ClusterID, "err", err)
			continue
		}
		report.CheckedAt = row.CheckedAt
		if m.latest[row.ClusterID] == nil {
			m.latest[row.ClusterID] = report
		}
	}
	return nil
}

// save 在后台存下这个集群的完整结果；存不进去只影响重启后（记一条告警），不影响这一份快照
func (m *Memory) save(clusterID string, report *apm.ConformanceReport) {
	if m.store == nil {
		return
	}
	m.spawn(func() {
		b, err := json.Marshal(report)
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
			defer cancel()
			err = m.store.Save(ctx, &database.ConformanceReport{ClusterID: clusterID, CheckedAt: report.CheckedAt, ReportJSON: string(b)})
		}
		if err != nil {
			log.Warn("接入体检的结果没存下来，主控重启后要等 Station 下一次带", "cluster", clusterID, "err", err)
		}
	})
}
