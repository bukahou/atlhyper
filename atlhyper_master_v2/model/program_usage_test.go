package model

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

// 各行同一格加起来就是整台的；每一格各排各的；「其他」一直在最后
func TestMachineProgramsOf(t *testing.T) {
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	usage := &metrics.ProgramUsage{Reported: true, Lists: []metrics.ProgramList{{Resource: metrics.ProgramCPU, StepSeconds: 30, Times: []time.Time{at, at.Add(30 * time.Second)}, Total: []float64{100, 20},
		Rows: []metrics.ProgramRow{
			{Kind: metrics.ProgramTimer, Unit: "cron", Program: "backup.py", Values: []float64{30, 0}},
			{Kind: metrics.ProgramService, Unit: "shop", Values: []float64{5, 21}},
			{Kind: metrics.ProgramContainer, Container: "shop-web", Values: []float64{9, 0}},
		}}}}
	got := MachineProgramsOf(usage, ProgramsOK, at, at.Add(time.Hour))
	list, text := got.Lists[0], ""
	for _, r := range list.Rows {
		text += fmt.Sprintf("%s %q %q 平均%.4g 最高%.4g 占%.3g %v\n", r.Kind, r.Name, r.Inside, r.Value, r.Peak, r.Share, r.Points)
	}
	want := `timer "backup.py" "cron" 平均15 最高30 占24.8 [30 0]
service "shop" "" 平均13 最高21 占21.5 [5 21]
container "shop-web" "" 平均4.5 最高9 占7.44 [9 0]
other "" "" 平均28 最高56 占46.3 [56 0]
`
	if text != want {
		t.Errorf("有\n%s要\n%s", text, want)
	}
	if fmt.Sprint(list.Total, list.Order, list.Times) != "[100 21] [[0 2 1 3] [1]] [2030-01-01T00:00:00Z 2030-01-01T00:00:30Z]" {
		t.Errorf("%v %v %v", list.Total, list.Order, list.Times)
	}
	if fmt.Sprint(got.NotCounted) != "[memory disk read write]" {
		t.Errorf("没有记的：%v", got.NotCounted)
	}
	if none := MachineProgramsOf(nil, ProgramsNoData, at, at); none.Lists == nil || none.NotCounted == nil || len(none.NotCounted) != 0 {
		t.Errorf("%+v", none)
	}
}

// 同一个程序在几张排行里同一种颜色；七个以内各不相同，再多时同一张里也尽量不重；「其他」是 0
func TestProgramColors(t *testing.T) {
	at := []time.Time{time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	list := func(resource metrics.ProgramResource, names ...string) metrics.ProgramList {
		out := metrics.ProgramList{Resource: resource, Times: at, Total: []float64{100}}
		for _, name := range names {
			out.Rows = append(out.Rows, metrics.ProgramRow{Kind: metrics.ProgramService, Unit: name, Values: []float64{1}})
		}
		return out
	}
	usage := &metrics.ProgramUsage{Reported: true, Lists: []metrics.ProgramList{
		list(metrics.ProgramCPU, "a", "b", "c", "d", "e"), list(metrics.ProgramMemory, "f", "c", "g", "a"), list(metrics.ProgramDisk, "h", "i", "a", "b")}}
	color := map[string]int{}
	for _, l := range MachineProgramsOf(usage, ProgramsOK, at[0], at[0]).Lists {
		seen := map[int]string{}
		for _, r := range l.Rows {
			if other := seen[r.Color]; other != "" {
				t.Errorf("%s：%s 与 %s 同一种颜色", l.Resource, r.Name, other)
			}
			seen[r.Color] = r.Name + r.Kind
			if c, ok := color[r.Name]; ok && c != r.Color {
				t.Errorf("%s：%s 换了颜色", l.Resource, r.Name)
			}
			color[r.Name] = r.Color
			if (r.Kind == programOther) != (r.Color == 0) || r.Color > programColors {
				t.Errorf("%s：%s 是 %d", l.Resource, r.Name, r.Color)
			}
		}
	}
	first := map[int]bool{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		first[color[name]] = true
	}
	if len(first) != programColors {
		t.Errorf("前七个只用了 %d 种：%v", len(first), color)
	}
}
