package service

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// QueryIncidentEvidence 一起事件的证据：按看的人的权限裁的，与单独要一项权限的
type QueryIncidentEvidence interface {
	// GetLaneEvidence 故障链一环的证据（没有这起事件 model.ErrIncidentNotFound；链里没有这一环 model.ErrLaneNotFound）
	// access 调用人的权限：有 ai.analyze 时「为什么说是它」优先用调查结论；日志正文、剖析按权限给或锁住
	GetLaneEvidence(ctx context.Context, incidentID, entityKey string, now time.Time, access model.EvidenceAccess) (*model.LaneEvidence, error)
	// GetIncidentPrograms 事件开始那会儿谁在用（程序名：调用方要先核对 programs.read）；与用量无关的事件是空的，没有这起事件 model.ErrIncidentNotFound
	GetIncidentPrograms(ctx context.Context, incidentID string, now time.Time) (*model.IncidentPrograms, error)
}
