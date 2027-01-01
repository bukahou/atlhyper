package incidents

import (
	"math"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/metrics"
)

// fixturePrograms 谁在用：一台外面的机器（备份脚本从 24 分钟前开始吃 CPU、写盘），一个节点（Pod 合成一行）
func fixturePrograms() map[string]model.MachinePrograms {
	const mib = 1 << 20
	type use struct {
		kind                metrics.ProgramKind
		unit, program, name string
		cpu, memory         float64
		read, write         float64
		late                bool // 24 分钟前才开始
	}
	end := time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)
	start := end.Add(-time.Hour)
	view := func(uses []use, idle float64) model.MachinePrograms {
		usage := &metrics.ProgramUsage{Reported: true, Alive: true}
		list := func(resource metrics.ProgramResource, step int, of func(use) float64, rest float64) {
			l := metrics.ProgramList{Resource: resource, StepSeconds: step}
			for at := start; at.Before(end); at = at.Add(time.Duration(step) * time.Second) {
				l.Times, l.Total = append(l.Times, at), append(l.Total, rest)
			}
			for n, u := range uses {
				if of(u) == 0 {
					continue
				}
				row := metrics.ProgramRow{Kind: u.kind, Unit: u.unit, Program: u.program, Container: u.name, Values: make([]float64, len(l.Times))}
				for i, at := range l.Times {
					if u.late && at.Before(end.Add(-24*time.Minute)) {
						continue
					}
					wave := 1 + 0.18*math.Sin(float64(i*(n+3))/7)
					if resource == metrics.ProgramMemory {
						wave = 1
					}
					row.Values[i] = math.Round(of(u)*wave*100) / 100
					l.Total[i] += row.Values[i]
				}
				l.Rows = append(l.Rows, row)
			}
			usage.Lists = append(usage.Lists, l)
		}
		list(metrics.ProgramCPU, 30, func(u use) float64 { return u.cpu }, idle)
		list(metrics.ProgramMemory, 60, func(u use) float64 { return u.memory * mib }, 210*mib)
		list(metrics.ProgramDisk, 60, func(u use) float64 { return (u.read + u.write) * mib }, 0)
		list(metrics.ProgramRead, 60, func(u use) float64 { return u.read * mib }, 0)
		list(metrics.ProgramWrite, 60, func(u use) float64 { return u.write * mib }, 0)
		return model.MachineProgramsOf(usage, model.ProgramsOK, start, end)
	}
	return map[string]model.MachinePrograms{
		"machine": view([]use{
			{kind: metrics.ProgramTimer, unit: "cron", program: "nightly-report-with-a-rather-long-name.py", cpu: 58, memory: 412, read: 21, write: 64, late: true},
			{kind: metrics.ProgramService, unit: "postgresql", cpu: 9, memory: 1310, read: 1.2, write: 3.4},
			{kind: metrics.ProgramSession, program: "node", cpu: 4.2, memory: 640, write: 0.3},
			{kind: metrics.ProgramContainer, name: "shop-web-1", cpu: 3.1, memory: 182, read: 0.1},
			{kind: metrics.ProgramService, unit: "nginx", cpu: 1.4, memory: 46, write: 0.2},
			{kind: metrics.ProgramService, unit: "atlhyper-agent", cpu: 0.6, memory: 62},
			{kind: metrics.ProgramSession, cpu: 0.4, memory: 31},
			{kind: metrics.ProgramService, unit: "systemd-journald", cpu: 0.2, memory: 58, write: 0.4},
		}, 0.7),
		"node": view([]use{
			{kind: metrics.ProgramPods, cpu: 21, memory: 5400, read: 2.1, write: 6.2},
			{kind: metrics.ProgramService, unit: "k3s", cpu: 7.5, memory: 1480, write: 2.6},
			{kind: metrics.ProgramService, unit: "containerd", cpu: 1.9, memory: 240, write: 0.8},
			{kind: metrics.ProgramService, unit: "systemd-journald", cpu: 0.3, memory: 71, write: 0.3},
		}, 0.4),
	}
}

// fixtureIncidentPrograms 事件开始那会儿谁在用：节点的 CPU 与内存；外面的机器的盘快满了；说不出的
func fixtureIncidentPrograms() map[string]model.IncidentPrograms {
	views := fixturePrograms()
	onset := time.Date(2027, 2, 1, 2, 35, 0, 0, time.UTC)
	say := func(host string, outside bool, resource metrics.ProgramResource, span model.UsageSpan, usage *model.MachinePrograms) model.IncidentUsage {
		from := onset.Add(-usageLinkLook)
		if span == model.UsageBefore {
			from = onset.Add(-usageFillLook)
		}
		item := model.NewIncidentUsage(host, outside, resource, span, from, onset.Add(usageLinkLook))
		if usage != nil {
			item.NameFrom(usage, maxUsagePrograms)
		}
		return item
	}
	node, machine := views["node"], views["machine"]
	return map[string]model.IncidentPrograms{
		"node":    {Items: []model.IncidentUsage{say("node-2", false, metrics.ProgramCPU, model.UsageAtPeak, &node), say("node-2", false, metrics.ProgramMemory, model.UsageAtPeak, &node)}},
		"machine": {Items: []model.IncidentUsage{say("backup-01", true, metrics.ProgramWrite, model.UsageBefore, &machine)}},
		"unknown": {Items: []model.IncidentUsage{say("node-2", false, metrics.ProgramCPU, model.UsageAtPeak, &model.MachinePrograms{State: model.ProgramsAgentOld}), say("node-2", false, metrics.ProgramMemory, model.UsageAtPeak, nil)}},
	}
}

func TestWebFixtures_Programs(t *testing.T) {
	querytest.CheckWebFixtures(t, map[string]any{"machine-programs": fixturePrograms(), "incident-programs": fixtureIncidentPrograms()})
}
