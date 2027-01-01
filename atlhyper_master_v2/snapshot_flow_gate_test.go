package atlhyper_master_v2

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// gatedIncidentRepo 事件库的每一次写之前先过一道 gate：出错就不写（模拟写锁被占着）、等一会儿再写（模拟写得慢）；gate 为 nil 时照写
type gatedIncidentRepo struct {
	database.AIOpsIncidentRepository
	gate func(ctx context.Context, op, key string) error
}

func (r *gatedIncidentRepo) pass(ctx context.Context, op, key string) error {
	if r.gate == nil {
		return nil
	}
	return r.gate(ctx, op, key)
}

func (r *gatedIncidentRepo) CreateIncident(ctx context.Context, inc *database.AIOpsIncident) error {
	if err := r.pass(ctx, "CreateIncident", inc.ID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.CreateIncident(ctx, inc)
}

func (r *gatedIncidentRepo) SetCoGroup(ctx context.Context, groupID string, incidentIDs []string) error {
	if err := r.pass(ctx, "SetCoGroup", groupID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetCoGroup(ctx, groupID, incidentIDs)
}

func (r *gatedIncidentRepo) SetBlamed(ctx context.Context, incidentID, blamed string) error {
	if err := r.pass(ctx, "SetBlamed", incidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetBlamed(ctx, incidentID, blamed)
}

func (r *gatedIncidentRepo) SetHappened(ctx context.Context, incidentID, happened string) error {
	if err := r.pass(ctx, "SetHappened", incidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetHappened(ctx, incidentID, happened)
}

func (r *gatedIncidentRepo) SetCoGroupRule(ctx context.Context, incidentID, rule string) error {
	if err := r.pass(ctx, "SetCoGroupRule", incidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetCoGroupRule(ctx, incidentID, rule)
}

func (r *gatedIncidentRepo) SetExpected(ctx context.Context, id, ref, label string, until time.Time) error {
	if err := r.pass(ctx, "SetExpected", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetExpected(ctx, id, ref, label, until)
}

func (r *gatedIncidentRepo) MarkExpectedOverdue(ctx context.Context, id string, at time.Time) error {
	if err := r.pass(ctx, "MarkExpectedOverdue", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.MarkExpectedOverdue(ctx, id, at)
}

func (r *gatedIncidentRepo) UpdateState(ctx context.Context, id, state string) error {
	if err := r.pass(ctx, "UpdateState", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.UpdateState(ctx, id, state)
}

func (r *gatedIncidentRepo) RaiseSeverity(ctx context.Context, id, severity string, peakRisk float64) error {
	if err := r.pass(ctx, "RaiseSeverity", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.RaiseSeverity(ctx, id, severity, peakRisk)
}

func (r *gatedIncidentRepo) MarkEscalated(ctx context.Context, id string, escalatedAt time.Time) error {
	if err := r.pass(ctx, "MarkEscalated", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.MarkEscalated(ctx, id, escalatedAt)
}

func (r *gatedIncidentRepo) SetAnomalyDuration(ctx context.Context, id string, endedAt time.Time) error {
	if err := r.pass(ctx, "SetAnomalyDuration", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetAnomalyDuration(ctx, id, endedAt)
}

func (r *gatedIncidentRepo) Resolve(ctx context.Context, id string, resolvedAt time.Time, reason string) error {
	if err := r.pass(ctx, "Resolve", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.Resolve(ctx, id, resolvedAt, reason)
}

func (r *gatedIncidentRepo) UpdateRootCause(ctx context.Context, id, rootCause string) error {
	if err := r.pass(ctx, "UpdateRootCause", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.UpdateRootCause(ctx, id, rootCause)
}

func (r *gatedIncidentRepo) UpdatePeakRisk(ctx context.Context, id string, peakRisk float64) error {
	if err := r.pass(ctx, "UpdatePeakRisk", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.UpdatePeakRisk(ctx, id, peakRisk)
}

func (r *gatedIncidentRepo) RecordRecurrence(ctx context.Context, id, state string, entry *database.AIOpsIncidentTimeline) error {
	if err := r.pass(ctx, "RecordRecurrence", id); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.RecordRecurrence(ctx, id, state, entry)
}

func (r *gatedIncidentRepo) AddEntity(ctx context.Context, entity *database.AIOpsIncidentEntity) error {
	if err := r.pass(ctx, "AddEntity", entity.IncidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.AddEntity(ctx, entity)
}

func (r *gatedIncidentRepo) AddTimeline(ctx context.Context, entry *database.AIOpsIncidentTimeline) error {
	if err := r.pass(ctx, "AddTimeline", entry.IncidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.AddTimeline(ctx, entry)
}

func (r *gatedIncidentRepo) UpsertSignal(ctx context.Context, signal *database.AIOpsIncidentSignal) error {
	if err := r.pass(ctx, "UpsertSignal", signal.IncidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.UpsertSignal(ctx, signal)
}

func (r *gatedIncidentRepo) SaveLink(ctx context.Context, link *database.AIOpsIncidentLink) error {
	if err := r.pass(ctx, "SaveLink", link.IncidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SaveLink(ctx, link)
}

func (r *gatedIncidentRepo) UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error {
	if err := r.pass(ctx, "UnlinkIncident", incidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.UnlinkIncident(ctx, incidentID, at)
}

func (r *gatedIncidentRepo) UpsertImpact(ctx context.Context, impact *database.AIOpsIncidentImpact, limit int) (stored bool, err error) {
	if err := r.pass(ctx, "UpsertImpact", impact.IncidentID); err != nil {
		return false, err
	}
	return r.AIOpsIncidentRepository.UpsertImpact(ctx, impact, limit)
}

func (r *gatedIncidentRepo) MarkImpactChecked(ctx context.Context, incidentID, source string, at time.Time) error {
	if err := r.pass(ctx, "MarkImpactChecked", incidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.MarkImpactChecked(ctx, incidentID, source, at)
}

func (r *gatedIncidentRepo) UpsertK8sEvent(ctx context.Context, event *database.AIOpsIncidentK8sEvent, limit int) error {
	if err := r.pass(ctx, "UpsertK8sEvent", event.IncidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.UpsertK8sEvent(ctx, event, limit)
}

func (r *gatedIncidentRepo) SetRecovery(ctx context.Context, rec *database.AIOpsIncidentRecovery) error {
	if err := r.pass(ctx, "SetRecovery", rec.IncidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.SetRecovery(ctx, rec)
}

func (r *gatedIncidentRepo) DeleteRecovery(ctx context.Context, incidentID string) error {
	if err := r.pass(ctx, "DeleteRecovery", incidentID); err != nil {
		return err
	}
	return r.AIOpsIncidentRepository.DeleteRecovery(ctx, incidentID)
}
