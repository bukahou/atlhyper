package model

import (
	"hash/fnv"
	"slices"
	"time"

	"AtlHyper/model_v3/metrics"
)

// ProgramsState 说不说得出每个程序用了多少；说不出是为什么
type ProgramsState string

const (
	ProgramsOK         ProgramsState = "ok"
	ProgramsAgentOld   ProgramsState = "agent_old"   // 这台机器在报，但它的 Agent 还不会报这个：更新之后才有
	ProgramsOff        ProgramsState = "off"         // 这台关着：外面的机器在「收什么」里，节点在安装包里
	ProgramsStationOld ProgramsState = "station_old" // 这个环境的 Station 还不会查：更新之后才有
	ProgramsNotOnMac   ProgramsState = "not_on_mac"  // Mac 上还没有做
	ProgramsNoData     ProgramsState = "no_data"     // 这段时间这台机器什么都没有报
)

// MachinePrograms 一台节点或外面的机器一段时间里谁在用
type MachinePrograms struct {
	State ProgramsState `json:"state"`
	Start string        `json:"start"`
	End   string        `json:"end"`
	Lists []ProgramList `json:"lists"`
	// NotCounted 这台机器的系统没有按程序记的那几样（老系统的读写）；State 不是 ok 时为空
	NotCounted []metrics.ProgramResource `json:"notCounted"`
}

// ProgramList 一样东西的排行与曲线
type ProgramList struct {
	// Resource 哪一样，Rows 与 Total 的单位跟着它：cpu 是占整台机器的百分之几，memory 是字节，disk（读与写合起来）、read、write 是字节每秒
	Resource    metrics.ProgramResource `json:"resource"`
	StepSeconds int                     `json:"stepSeconds"`
	Times       []string                `json:"times"` // 有数的各格开始的时刻
	Total       []float64               `json:"total"` // 各格整台一共；Rows 的 points 加起来就是它
	Rows        []ProgramRow            `json:"rows"`  // 整段里平均用得最多的在前，「其他」一直在最后
	// Order 每一格里谁用得多：Rows 的下标，多的在前；那一格没有用的不在里面，「其他」在最后
	Order [][]int `json:"order"`
}

// ProgramOther 没有单独列出来的合起来
const ProgramOther = "other"

// ProgramRow 一行
type ProgramRow struct {
	Kind string `json:"kind"` // metrics.ProgramKind，或 other
	// Name 程序、脚本、服务或容器的名字。所有的 Pod、其他，与登录会话里认不出是哪个程序的，为空：由页面按 Kind 写
	Name string `json:"name"`
	// Inside 在哪个服务里跑的；Name 就是服务自己时为空
	Inside string `json:"inside"`
	// Color 是谁的颜色 1–7，同一个程序在几张排行里一样；0 是「其他」
	Color  int       `json:"color"`
	Value  float64   `json:"value"` // 整段的平均
	Peak   float64   `json:"peak"`  // 最高的一格
	Share  float64   `json:"share"` // 占用掉的全部的百分之几（整段）
	Points []float64 `json:"points"`
}

// ProgramsStateOf Station 答上来了：有没有每个程序的用量，没有是为什么
func ProgramsStateOf(usage metrics.ProgramUsage) ProgramsState {
	switch {
	case !usage.Alive:
		return ProgramsNoData
	case !usage.Reported && usage.Off:
		return ProgramsOff
	case !usage.Reported:
		return ProgramsAgentOld
	}
	return ProgramsOK
}

// MachineProgramsOf Station 答的换成可以直接画的样子；usage 为 nil 是没有答上来，state 写着为什么
func MachineProgramsOf(usage *metrics.ProgramUsage, state ProgramsState, start, end time.Time) MachinePrograms {
	out := MachinePrograms{State: state, Start: start.UTC().Format(time.RFC3339), End: end.UTC().Format(time.RFC3339), Lists: []ProgramList{}, NotCounted: []metrics.ProgramResource{}}
	if usage == nil || !usage.Reported {
		return out
	}
	has := map[metrics.ProgramResource]bool{}
	for _, list := range usage.Lists {
		has[list.Resource] = true
		out.Lists = append(out.Lists, programListOf(list))
	}
	for _, resource := range metrics.ProgramResources {
		if !has[resource] {
			out.NotCounted = append(out.NotCounted, resource)
		}
	}
	paintPrograms(out.Lists)
	return out
}

// programColors 一共几种颜色
const programColors = 7

// paintPrograms 给每个程序定颜色：先照名字算（换一段时间看多半还是那一种），前面用得多的已经用了就换一种；
// 七种都用过之后，只求同一张排行里不重
func paintPrograms(lists []ProgramList) {
	painted, taken := map[string]int{}, map[int]bool{}
	who := func(r ProgramRow) string {
		if r.Name == "" {
			return r.Kind
		}
		return r.Name + "\x00" + r.Inside
	}
	for _, list := range lists {
		here := map[int]bool{}
		for _, r := range list.Rows {
			here[painted[who(r)]] = true
		}
		for i := range list.Rows {
			row := &list.Rows[i]
			if row.Kind == ProgramOther {
				continue
			}
			if painted[who(*row)] == 0 {
				painted[who(*row)] = freeProgramColor(who(*row), taken, here)
			}
			row.Color = painted[who(*row)]
			taken[row.Color], here[row.Color] = true, true
		}
	}
}

func freeProgramColor(name string, avoid ...map[int]bool) int {
	sum := fnv.New32a()
	sum.Write([]byte(name))
	first := int(sum.Sum32() % programColors)
	for _, used := range avoid {
		for i := range programColors {
			if color := (first+i)%programColors + 1; !used[color] {
				return color
			}
		}
	}
	return first + 1
}

func programListOf(in metrics.ProgramList) ProgramList {
	out := ProgramList{Resource: in.Resource, StepSeconds: in.StepSeconds, Times: make([]string, len(in.Times)), Total: slices.Clone(in.Total), Order: make([][]int, len(in.Times))}
	listed := make([]float64, len(in.Times))
	for i, at := range in.Times {
		out.Times[i] = at.UTC().Format(time.RFC3339)
	}
	for _, r := range in.Rows {
		row := ProgramRow{Kind: string(r.Kind), Name: r.Program, Inside: r.Unit, Points: r.Values}
		if r.Program == "" {
			row.Name, row.Inside = r.Unit+r.Container, ""
		}
		for i := range listed {
			listed[i] += r.Values[i]
		}
		out.Rows = append(out.Rows, row)
	}
	rest := ProgramRow{Kind: ProgramOther, Points: make([]float64, len(listed))}
	for i := range listed {
		// 整台的与各个程序的不是同一刻读的，会差一点：合计不小于列出来的加起来
		out.Total[i] = max(out.Total[i], listed[i])
		rest.Points[i] = out.Total[i] - listed[i]
	}
	out.Rows = append(out.Rows, rest)
	whole := sumOf(out.Total)
	for i := range out.Rows {
		row := &out.Rows[i]
		if len(row.Points) > 0 {
			row.Value, row.Peak = sumOf(row.Points)/float64(len(row.Points)), slices.Max(row.Points)
		}
		if whole > 0 {
			row.Share = sumOf(row.Points) / whole * 100
		}
	}
	for at := range out.Order {
		out.Order[at] = []int{}
		for i, row := range out.Rows {
			if row.Points[at] > 0 {
				out.Order[at] = append(out.Order[at], i)
			}
		}
		last := len(out.Rows) - 1
		slices.SortStableFunc(out.Order[at], func(a, b int) int {
			switch x, y := out.Rows[a].Points[at], out.Rows[b].Points[at]; {
			case a == last || (b != last && x < y):
				return 1
			case b == last || x > y:
				return -1
			}
			return 0
		})
	}
	return out
}

func sumOf(values []float64) (sum float64) {
	for _, v := range values {
		sum += v
	}
	return sum
}
