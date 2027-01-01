package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/investigate/nextstep"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// IncidentDetailReader 事件详情，与事件页同一份（进行中、风险已回落在确认的带 Clearing，累计异常只算到回落）；aiops.Engine 满足
type IncidentDetailReader interface {
	GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
}

// nextStepEvidence 这起事件现在在哪一步（与事件页同一份）；拿不到事件页那一份时按库里的状态写规则，回落的进度写明没读到
type nextStepEvidence struct {
	incident    *aiops.Incident
	observation *aiops.IncidentObservation
	partial     bool
}

func (src *sources) readNextStep(ctx context.Context, inc *database.AIOpsIncident) nextStepEvidence {
	if src.details != nil {
		detail, err := src.details.GetIncidentDetail(ctx, inc.ID)
		if err == nil && detail != nil {
			return nextStepEvidence{incident: &detail.Incident, observation: detail.Observation}
		}
		log.Warn("读事件详情失败，上下文里平台的规则按库里的状态写", "incident", inc.ID, "err", err)
	}
	out := &aiops.Incident{ID: inc.ID, State: aiops.EntityState(inc.State), Source: inc.Source, StartedAt: inc.StartedAt, EscalatedAt: inc.EscalatedAt, ResolvedAt: inc.ResolvedAt}
	if inc.DetectorKey != "" {
		out.Detector = &aiops.IncidentDetector{Key: inc.DetectorKey, Target: inc.DetectorTarget}
	}
	if inc.ExpectedKind != "" && inc.ExpectedUntil != nil {
		out.Expected = &aiops.IncidentExpected{Kind: inc.ExpectedKind, Until: *inc.ExpectedUntil, OverdueAt: inc.ExpectedOverdueAt}
	}
	return nextStepEvidence{incident: out, partial: true}
}

func (n nextStepEvidence) render(loc *time.Location) string {
	text := nextstep.Describe(n.incident, n.observation, loc)
	if text != "" && n.partial && n.incident.State != aiops.StateRecovery {
		text += "\n有没有开始回落，这一次没读到。"
	}
	return text
}
