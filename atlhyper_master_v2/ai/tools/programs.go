package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

type queryProgramsParams struct {
	Name  string `json:"name" jsonschema:"哪一台：节点名，或不在 K8s 里的机器名"`
	Since string `json:"since,omitempty" jsonschema:"最近多久，如 15m、1h、24h（不填为 1h，最多 7 天）；与 start / end 只给一种"`
	Start string `json:"start,omitempty" jsonschema:"开始的时刻（RFC 3339，带偏移），与 end 一起给"`
	End   string `json:"end,omitempty" jsonschema:"结束的时刻（RFC 3339，带偏移）"`
}

// programsTool 一台节点或机器上谁在用
func programsTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryProgramsParams]{
		Name: "query_programs",
		Description: "一台节点或不在 K8s 里的机器上，每个程序用了多少 CPU、内存、磁盘读写：这台的 CPU 高、内存紧、盘忙，要知道是谁时用它；事件里的，start / end 给它开始前后的几分钟。" +
			"cpu 是占整台机器的百分之几，memory 是字节，disk（读写合起来）、read、write 是字节每秒。" +
			"每一样里 programs 按整段平均从多到少：average 平均、peak 最高的一格、sharePct 占用掉的全部的百分之几；highest 是整台最高的那一格：什么时候、一共多少、当时用得最多的几个。" +
			"kind：service 服务 / timer 定时任务 / session 有人登录之后跑的 / container 不归 K8s 管的容器 / pods 这台节点上所有的 Pod 合起来（是哪个 Pod 另查） / other 没有列出来的合起来；inside 是在哪个服务里跑的。" +
			"state 不是 ok 时说不出是谁，⛔ 不当成没有程序在用：off 是这台关着、没有去读，agent_old 是这台的 Agent 要更新，not_on_mac 是 Mac 上还没有，no_data 是这段时间什么都没有报。notCounted 是这台的系统不按程序记的几样。",
		Permission:  toolkit.PermProgramsRead,
		Sensitivity: toolkit.S1Content,
		Label:       toolkit.LabelPrograms,
		Handler: func(ctx context.Context, clusterID string, p queryProgramsParams) (string, error) {
			if p.Name == "" {
				return "", errors.New("要写明是哪一台（name）")
			}
			window, err := commandWindow(p.Since, p.Start, p.End, time.Now())
			if err != nil {
				return "", err
			}
			return queryPrograms(ctx, d, clusterID, p.Name, window)
		},
	})
}

func queryPrograms(ctx context.Context, d Deps, clusterID, name string, window command.TimeWindow) (string, error) {
	start, end := window.Range(time.Now(), time.Hour)
	host, mac, err := programsHost(ctx, d, clusterID, name)
	if err != nil {
		return "", err
	}
	if mac {
		return marshal(programsSaid(name, model.MachineProgramsOf(nil, model.ProgramsNotOnMac, start, end)))
	}
	params := command.QueryMetricsParams{SubAction: command.MetricsProgramUsage, NodeName: host, StartTime: start.UTC().Format(time.RFC3339), EndTime: end.UTC().Format(time.RFC3339)}
	raw, err := runCommand(ctx, d, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionQueryMetrics, Source: command.SourceAI, Params: params.ToParams()})
	if err != nil {
		return "", fmt.Errorf("查这台上谁在用失败: %w", err)
	}
	var usage metrics.ProgramUsage
	if err := json.Unmarshal([]byte(raw), &usage); err != nil {
		return "", fmt.Errorf("Station 返回的用量读不懂: %w", err)
	}
	return marshal(programsSaid(name, model.MachineProgramsOf(&usage, model.ProgramsStateOf(usage), start, end)))
}

// programsHost 名字换成指标里的主机：先看是不是登记过的机器，不是就当成节点
func programsHost(ctx context.Context, d Deps, clusterID, name string) (host string, mac bool, err error) {
	if d.Machines == nil {
		return name, false, nil
	}
	list, err := d.Machines.ListMachines(ctx, clusterID)
	if err != nil {
		return "", false, fmt.Errorf("读机器的清单失败: %w", err)
	}
	for _, m := range list.Machines {
		if m.Name != name {
			continue
		}
		detail, err := d.Machines.GetMachine(ctx, m.ID)
		if err != nil {
			return "", false, fmt.Errorf("读这台机器失败: %w", err)
		}
		return machine.HostID(name), detail != nil && detail.Node != nil && detail.Node.Platform == machine.SystemMac, nil
	}
	return name, false, nil
}

// maxProgramsAtHighest 最高的那一格写几个
const maxProgramsAtHighest = 3

type programsAnswer struct {
	Name       string                    `json:"name"`
	State      model.ProgramsState       `json:"state"`
	Start      string                    `json:"start"`
	End        string                    `json:"end"`
	Usage      []programsOfResource      `json:"usage"`
	NotCounted []metrics.ProgramResource `json:"notCounted"`
}

type programsOfResource struct {
	Resource metrics.ProgramResource `json:"resource"`
	Programs []programSaid           `json:"programs"`
	Highest  *programsHighest        `json:"highest"`
}

type programSaid struct {
	Kind     string  `json:"kind"`
	Name     string  `json:"name,omitempty"`
	Inside   string  `json:"inside,omitempty"`
	Average  float64 `json:"average"`
	Peak     float64 `json:"peak"`
	SharePct float64 `json:"sharePct"`
}

type programsHighest struct {
	At    string          `json:"at"`
	Total float64         `json:"total"`
	Top   []programAmount `json:"top"`
}

type programAmount struct {
	Kind   string  `json:"kind"`
	Name   string  `json:"name,omitempty"`
	Inside string  `json:"inside,omitempty"`
	Amount float64 `json:"amount"`
}

// programsSaid 给模型的只有平均、最高与最高的那一格，不给一格一格的点
func programsSaid(name string, in model.MachinePrograms) programsAnswer {
	out := programsAnswer{Name: name, State: in.State, Start: in.Start, End: in.End, Usage: []programsOfResource{}, NotCounted: in.NotCounted}
	for _, list := range in.Lists {
		said := programsOfResource{Resource: list.Resource, Programs: []programSaid{}}
		for _, r := range list.Rows {
			if r.Peak > 0 {
				said.Programs = append(said.Programs, programSaid{Kind: r.Kind, Name: r.Name, Inside: r.Inside, Average: roundMs(r.Value), Peak: roundMs(r.Peak), SharePct: roundMs(r.Share)})
			}
		}
		highest := -1
		for i, total := range list.Total {
			if highest < 0 || total > list.Total[highest] {
				highest = i
			}
		}
		if highest >= 0 {
			said.Highest = &programsHighest{At: list.Times[highest], Total: roundMs(list.Total[highest]), Top: []programAmount{}}
			for _, i := range list.Order[highest][:min(len(list.Order[highest]), maxProgramsAtHighest)] {
				r := list.Rows[i]
				said.Highest.Top = append(said.Highest.Top, programAmount{Kind: r.Kind, Name: r.Name, Inside: r.Inside, Amount: roundMs(r.Points[highest])})
			}
		}
		out.Usage = append(out.Usage, said)
	}
	return out
}
