package database

import (
	"context"
	"database/sql"
	"time"
)

// IncidentPostmortem 复盘的存储（A4）
type IncidentPostmortem struct {
	IncidentID   string
	ClusterID    string
	Status       string
	TimesJSON    string // 确认时存的四个时间；没确认为空串
	SectionsJSON string
	ItemsJSON    string
	DraftModel   string
	DraftedAt    time.Time // 零值 = 没起草过
	// DraftEvidenceAt 草稿按几点的情况写的（开始取材料的时刻）；没起草过、改版前起草的为零。DraftReportID 依据哪一份调查报告，没有为 0
	DraftEvidenceAt time.Time
	DraftReportID   int64
	// Edited 现在的正文有人写过或改过
	Edited      bool
	DraftError  string
	UpdatedAt   time.Time
	ConfirmedBy string
	ConfirmedAt time.Time // 零值 = 没确认
	// SkipReason AtlHyper 自己把复盘标成「不需要」的原因码（model.PostmortemSkip*）；人标的、其余状态为空串
	SkipReason string
}

// IncidentPostmortemRepository 复盘
type IncidentPostmortemRepository interface {
	// Get 没有时返回 nil, nil
	Get(ctx context.Context, incidentID string) (*IncidentPostmortem, error)
	Save(ctx context.Context, p *IncidentPostmortem) error
	// Statuses 一批事件的复盘状态（没有行的不在结果里）
	Statuses(ctx context.Context, incidentIDs []string) (map[string]string, error)
}

// IncidentPostmortemDialect SQL 方言
type IncidentPostmortemDialect interface {
	Select(incidentID string) (query string, args []any)
	Upsert(p *IncidentPostmortem) (query string, args []any)
	Statuses(incidentIDs []string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*IncidentPostmortem, error)
}
