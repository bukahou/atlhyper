package query

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/atlhyper_master_v2/machines/updates"
)

// program 一台机器上的程序：哪一版、要不要更新、更新到哪一步了
func (q *MachineQuery) program(m machines.Machine) model.MachineProgram {
	state, why := q.registry.CompareProgram(m)
	out := model.MachineProgram{State: model.MachineProgramState(state), Why: model.MachineProgramWhy(why), CanUpdate: q.registry.CanUpdate(m)}
	if m.Installed != nil {
		out.Version = m.Installed.Program
	}
	if u, ok := q.registry.LatestUpdate(m); ok {
		out.Update = &model.MachineUpdate{Version: u.Version, From: u.From, Phase: model.MachineUpdatePhase(u.Phase), Reason: model.MachineUpdateReason(u.Reason), By: u.By, Auto: u.By == "", AskedAt: stampOf(u.AskedAt), PhaseAt: stampOf(u.PhaseAt)}
		out.CanUpdate = out.CanUpdate && !underway(out.Update)
	}
	return out
}

// underway 在排、在换
func underway(u *model.MachineUpdate) bool {
	return u != nil && (updates.Phase(u.Phase) == updates.Queued || updates.Phase(u.Phase).Working())
}

// updates 一个集群里各台机器上的程序怎样更新
func (q *MachineQuery) updates(clusterID string, list []model.MachineView) model.MachineUpdates {
	out := model.MachineUpdates{Auto: q.registry.AutoUpdate(clusterID), StoppedBy: []string{}}
	if carried, ok := q.registry.CarriedProgram(); ok {
		out.Carried, out.Signed = carried.Version, carried.Signed
		if !carried.Built.IsZero() {
			out.BuiltAt = optionalStamp(&carried.Built)
		}
	}
	stopped := q.registry.UpdatesStoppedAt(clusterID)
	for _, m := range list {
		if m.Program.CanUpdate {
			out.Updatable++
		}
		if underway(m.Program.Update) {
			out.Running++
		}
		if slices.Contains(stopped, m.ID) {
			out.StoppedBy = append(out.StoppedBy, m.Name)
		}
	}
	return out
}
