// 调查上下文：这一轮起点前后几分钟，事件所在的节点上谁在用（每个程序的 CPU、内存、读写）。
// 程序名属于内容（programs.read）；读得到调查结论的权限更高，⛔ 不放进不看权限的地方（通知、事件列表）
package enricher

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

const (
	// programsLook 起点前后各看多久
	programsLook = 5 * time.Minute
	// maxProgramsNamed 每一样写前几个
	maxProgramsNamed = 3
)

// nodePrograms 一台节点上谁在用；note 不为空时说不出，写明为什么
type nodePrograms struct {
	usage model.MachinePrograms
	note  string
}

// fillPrograms 各节点一起问，共用一个时限；拿不到的写明，不拦着别的
func fillPrograms(ctx context.Context, src AgentQuerySource, clusterID string, nodes []nodeResource, round, now time.Time) {
	start, end := round.Add(-programsLook), round.Add(programsLook)
	ttl := nodeHistorySettledTTL
	if end.After(now.Add(-nodeHistorySettledAfter)) {
		ttl = nodeHistoryLiveTTL
	}
	if end.After(now) {
		end = now
	}
	qctx, cancel := context.WithTimeout(ctx, nodeHistoryTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for i := range nodes {
		if r := &nodes[i]; r.node != "" && src != nil {
			wg.Go(func() { r.programs = askPrograms(qctx, src, clusterID, r.node, start, end, ttl) })
		}
	}
	wg.Wait()
}

func askPrograms(ctx context.Context, src AgentQuerySource, clusterID, node string, start, end time.Time, ttl time.Duration) *nodePrograms {
	var usage metrics.ProgramUsage
	p := command.QueryMetricsParams{SubAction: command.MetricsProgramUsage, NodeName: node, StartTime: start.UTC().Format(time.RFC3339), EndTime: end.UTC().Format(time.RFC3339)}
	if err := src.RunInto(ctx, clusterID, command.ActionQueryMetrics, p, ttl, &usage); err != nil {
		log.Warn("查节点上谁在用失败，上下文里写明拿不到", "node", node, "err", err)
		return &nodePrograms{note: "没有答上来，也可能是 Station 还不认得这种查询"}
	}
	switch state := model.ProgramsStateOf(usage); state {
	case model.ProgramsOK:
		return &nodePrograms{usage: model.MachineProgramsOf(&usage, state, start, end)}
	case model.ProgramsAgentOld:
		return &nodePrograms{note: "这台的 Agent 还不会报，要更新"}
	default:
		return &nodePrograms{note: "这几分钟这台什么都没有报"}
	}
}

var programResourceText = map[metrics.ProgramResource]string{metrics.ProgramCPU: "CPU", metrics.ProgramMemory: "内存", metrics.ProgramDisk: "磁盘读写"}

// render 每一样写整台最高的那一格是谁；读与写分开的不另写
func (p *nodePrograms) render(loc *time.Location) string {
	if p == nil {
		return ""
	}
	lead := fmt.Sprintf("- 谁在用（这一轮起点前后各 %s，整台最高的那一格）：", spanText(programsLook))
	if p.note != "" {
		return lead + "拿不到（" + p.note + "），⛔ 不当成没有程序在用\n"
	}
	var parts []string
	for _, list := range p.usage.Lists {
		name, highest := programResourceText[list.Resource], -1
		for i, total := range list.Total {
			if total > 0 && (highest < 0 || total > list.Total[highest]) {
				highest = i
			}
		}
		if name == "" || highest < 0 {
			continue
		}
		var who []string
		for _, i := range list.Order[highest] {
			if row := list.Rows[i]; row.Points[highest] > 0 && len(who) < maxProgramsNamed {
				who = append(who, programText(row.Kind, row.Name, row.Inside)+" "+programAmountText(list.Resource, row.Points[highest]))
			}
		}
		at, _ := time.Parse(time.RFC3339, list.Times[highest])
		parts = append(parts, fmt.Sprintf("%s（%s）%s", name, modeltime.Stamp(at, loc), strings.Join(who, "、")))
	}
	if len(parts) == 0 {
		return lead + "都用得几乎为零\n"
	}
	return lead + strings.Join(parts, "；") + "\n"
}

func programText(kind, name, inside string) string {
	switch {
	case kind == string(metrics.ProgramPods):
		return "所有的 Pod 合起来"
	case kind == model.ProgramOther:
		return "没有列出来的合起来"
	case name == "":
		return "登录后跑的其他程序"
	case inside != "":
		return name + "（在 " + inside + " 里）"
	}
	return name
}

func programAmountText(resource metrics.ProgramResource, v float64) string {
	switch resource {
	case metrics.ProgramCPU:
		return fmt.Sprintf("%.1f%%", v)
	case metrics.ProgramMemory:
		return memoryText(v)
	}
	return memoryText(v) + "/秒"
}
