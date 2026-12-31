package query

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

func programCells(at time.Time, times uint64, metric, direction string, total float64, rows ...programCell) []programCell {
	out := []programCell{{kind: string(metrics.ProgramTotal), value: total}}
	out = append(out, rows...)
	for i := range out {
		out[i].metric, out[i].direction, out[i].at = metric, direction, at
		if out[i].times = times; i > 0 {
			out[i].times = 1
		}
	}
	return out
}

func service(name string, value float64) programCell {
	return programCell{kind: string(metrics.ProgramService), unit: name + ".service", value: value}
}

func rowOf(list metrics.ProgramList, name string) string {
	for i, row := range list.Rows {
		if row.Unit+row.Container+"/"+row.Program == name {
			return fmt.Sprintf("%d %s %v", i, row.Kind, row.Values)
		}
	}
	return ""
}

// 一格里读过 4 次、只有 1 次里有它的，按 4 次平均；没有它的那一格是 0。读与写合起来的次数只数一遍
func TestProgramUsageOf(t *testing.T) {
	first, second := time.Unix(0, 0).UTC(), time.Unix(60, 0).UTC()
	timer := programCell{kind: string(metrics.ProgramTimer), unit: "backup.service", value: 0.4}
	cells := slices.Concat(
		programCells(first, 4, metrics.MetricProgramCPU, "", 2, service("backup", 0.8), service("shop", 1)),
		programCells(second, 4, metrics.MetricProgramCPU, "", 1, timer,
			programCell{kind: string(metrics.ProgramSession), program: "claude", value: 0.2}, programCell{kind: string(metrics.ProgramPods), value: 0.1},
			programCell{kind: string(metrics.ProgramContainer), container: "0123456789abcdef", value: 0.04}, programCell{kind: string(metrics.ProgramContainer), container: "feed", value: 0.04},
			programCell{kind: "else", unit: "x.service", value: 9}, programCell{kind: string(metrics.ProgramService), value: 9},
			programCell{kind: string(metrics.ProgramSession), program: "rm -rf <b>", value: 9}),
		programCells(first, 1, metrics.MetricProgramDiskIO, metrics.DiskRead, 10, service("shop", 4)),
		programCells(first, 1, metrics.MetricProgramDiskIO, metrics.DiskWrite, 30, service("shop", 20)),
	)
	got := programUsageOf(cells, map[string]string{"feed": "shop-web"}, 30, 60)
	if len(got.Lists) != 4 || !got.Reported {
		t.Fatalf("没有收到内存，不该有那一份：%+v", got)
	}
	cpu, disk := got.Lists[0], got.Lists[1]
	if fmt.Sprint(cpu.Total, cpu.StepSeconds, len(cpu.Times)) != "[50 25] 30 2" || len(cpu.Rows) != 6 {
		t.Errorf("%+v", cpu)
	}
	for name, want := range map[string]string{
		"backup/": "0 timer [20 10]", "shop/": "1 service [25 0]", "/claude": "2 session [0 5]", "/": "3 pods [0 2.5]", "0123456789ab/": "4 container [0 1]", "shop-web/": "5 container [0 1]",
	} {
		if have := rowOf(cpu, name); have != want {
			t.Errorf("%s：%s，要 %s", name, have, want)
		}
	}
	if disk.Resource != metrics.ProgramDisk || disk.Total[0] != 40 || rowOf(disk, "shop/") != "0 service [24]" || disk.StepSeconds != 60 {
		t.Errorf("%+v", disk)
	}
	if empty := programUsageOf(nil, nil, 30, 60); empty.Reported || empty.Lists == nil {
		t.Errorf("%+v", empty)
	}
}

// 平时不多、有一格冲到前几名的也要；一直排不上的不要
// 关着的只有一声「关着」；中途才关的，之前的照样有
func TestProgramUsageOf_Off(t *testing.T) {
	at := time.Unix(0, 0).UTC()
	off := []programCell{{metric: metrics.MetricProgramsOff, at: at.Add(time.Minute), value: 1, times: 1}}
	if got := programUsageOf(off, nil, 30, 60); !got.Off || got.Reported || len(got.Lists) != 0 {
		t.Errorf("%+v", got)
	}
	if got := programUsageOf(slices.Concat(programCells(at, 1, metrics.MetricProgramCPU, "", 1, service("shop", 1)), off), nil, 30, 60); !got.Off || !got.Reported || len(got.Lists) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestProgramUsageOf_Mac(t *testing.T) {
	mac := func(name string) programCell {
		return programCell{kind: string(metrics.ProgramPlain), program: name, value: 0.1}
	}
	list := programUsageOf(programCells(time.Unix(0, 0).UTC(), 1, metrics.MetricProgramCPU, "", 1, mac("Google Chrome He"), mac("<b>"), mac("")), nil, 60, 60).Lists[0]
	if len(list.Rows) != 1 || list.Rows[0].Program != "Google Chrome He" || list.Rows[0].Kind != metrics.ProgramPlain {
		t.Errorf("%+v", list.Rows)
	}
}

func TestProgramUsageOf_Peaks(t *testing.T) {
	first, second := time.Unix(0, 0).UTC(), time.Unix(60, 0).UTC()
	var usual, burst []programCell
	for i := range programRows + 3 {
		usual = append(usual, service(fmt.Sprintf("app-%02d", i), 0.05-float64(i)*0.001))
	}
	burst = append(burst, service("app-00", 0.001), service("burst", 0.03))
	list := programUsageOf(slices.Concat(programCells(first, 1, metrics.MetricProgramCPU, "", 1, usual...), programCells(second, 1, metrics.MetricProgramCPU, "", 1, burst...)), nil, 60, 60).Lists[0]
	if len(list.Rows) != programRows+1 || rowOf(list, "burst/") == "" || rowOf(list, "app-09/") != "" {
		t.Errorf("%d 行：%+v", len(list.Rows), list.Rows)
	}
}

func TestProgramStep(t *testing.T) {
	for window, want := range map[time.Duration][2]int{
		10 * time.Minute: {15, 60}, time.Hour: {30, 60}, 6 * time.Hour: {300, 300}, 24 * time.Hour: {900, 900}, 7 * 24 * time.Hour: {7200, 7200},
	} {
		if got := [2]int{programStep(window, metrics.ProgramCPUEvery), programStep(window, metrics.ProgramRestEvery)}; got != want {
			t.Errorf("%s：%v，要 %v", window, got, want)
		}
	}
}
