package query

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/atlhyper_master_v2/machines/containers"
	"AtlHyper/model_v3/machine"
)

// dockerView 一台机器上的容器：算出了事的在前，再是在跑的，再是别的停着的；一次都没有看到过时 counts 为 nil
func (q *MachineQuery) dockerView(m machines.Machine, cores int) (views []model.MachineContainer, counts *model.MachineContainerCounts, state model.MachineDockerState) {
	list, at, fresh := q.registry.Containers(m)
	views = make([]model.MachineContainer, 0, len(list))
	if !at.IsZero() {
		counts = &model.MachineContainerCounts{}
	}
	for i := range list {
		v := containerView(&list[i], cores)
		if counts != nil {
			switch v.State {
			case model.ContainerRunning:
				counts.Running++
			case model.ContainerStopped:
				counts.Stopped++
			}
			if v.Alerting {
				counts.Alerting++
			}
		}
		views = append(views, v)
	}
	rank := func(v model.MachineContainer) int {
		switch {
		case v.Alerting:
			return 0
		case v.State != model.ContainerStopped:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(views, func(a, b model.MachineContainer) int { return rank(a) - rank(b) })
	return views, counts, dockerState(m, at, fresh)
}

func dockerState(m machines.Machine, at time.Time, fresh bool) model.MachineDockerState {
	installed := machines.ReadState("")
	if m.Installed != nil {
		installed = m.Installed.Docker
	}
	switch {
	case fresh:
		return model.MachineDockerOK
	case !at.IsZero() && m.SilentSince.IsZero():
		return model.MachineDockerGone
	case !m.Collect.Docker, installed == machines.ReadUnsupported: // 收不了的见 MachineView.Lacks
		return model.MachineDockerOff
	case installed == machines.ReadMissing:
		return model.MachineDockerMissing
	case installed == machines.ReadDenied:
		return model.MachineDockerDenied
	}
	return model.MachineDockerWaiting
}

func containerView(c *containers.Container, cores int) model.MachineContainer {
	last := &c.State.Last
	v := model.MachineContainer{Name: c.Name, Image: last.Image, Project: last.Project, State: model.ContainerUnknown, Quiet: c.Quiet, Restarts: last.Restarts}
	switch c.Now {
	case containers.Running:
		v.State = model.ContainerRunning
		uptime, memory := last.UptimeSeconds, last.MemoryBytes
		v.UptimeSeconds, v.MemoryBytes = &uptime, &memory
		if last.CPUPct != nil && cores > 0 {
			share := *last.CPUPct / float64(cores)
			v.CPUPct = &share
		}
	case containers.Halted:
		stopped := c.State.Stopped
		v.State, v.StoppedAt, v.WhyQuiet = model.ContainerStopped, optionalStamp(&stopped.At), string(stopped.Why)
		v.Alerting = c.Alerting()
	}
	return v
}

// logDropView 最近一小时没有存下来的日志；没有的为 nil
func logDropView(d *machine.LogDrop) *model.MachineLogDrop {
	if d == nil || d.Lines == 0 {
		return nil
	}
	return &model.MachineLogDrop{Lines: d.Lines, Bytes: d.Bytes, LastAt: stampOf(d.LastAt), BytesPerMinute: machine.MaxLogBytesPerMinute}
}
