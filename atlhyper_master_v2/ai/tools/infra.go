package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

type queryNodesParams struct {
	Name string `json:"name,omitempty" jsonschema:"只看这个节点；不填为全部节点"`
}

type queryCapacityParams struct{}

// infraTools 节点指标（基础设施页同一份）与容量预测（容量页同一份）
func infraTools(d Deps) []*toolkit.Tool {
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[queryNodesParams]{
			Name: "query_nodes",
			Description: "各节点的 CPU、内存、磁盘、温度，与基础设施页、总览同一份（节点上采集的读数）：" +
				"CPU 使用率与每核负载、内存使用率、主磁盘与其余分区的使用率、CPU 温度、Pod 数、页面给的状态（内存吃紧 / 磁盘 / 正常 / 没有读数）；" +
				"nic 是物理网卡最近 windowHours 小时断过没有（state：steady 没断过 / dropped 断过、现在连着 / down 断开还没连回来 / unlinked 没在用 / " +
				"unknown 不知道——没有数据，不等于没断过；drops 断开几次，lastDropAt 最近一次的时刻，countedFrom 有值时更早的没有数据；节点重启不算断线）。" +
				"网卡断几秒又连上时 CPU、内存与节点就绪都看不出来，排查连不上、超时、丢连接时要看它；" +
				"节点按内存使用率从高到低排，mostMemoryUsed 是内存用得最多的那个（总览「最吃紧的节点」同一个取法）；summary 是整个集群的平均与合计。" +
				"问「哪个节点最吃紧」「节点的磁盘、温度」「节点的网络断过没有」时用它。",
			Mentions:    []toolkit.Mention{{Tools: []string{"query_capacity"}, Text: "磁盘多久会满用 %s。"}},
			Permission:  toolkit.PermMetricsRead,
			Sensitivity: toolkit.S0Shape,
			Refs: func(p queryNodesParams) []toolkit.Ref {
				if p.Name == "" {
					return nil
				}
				return []toolkit.Ref{{Kind: toolkit.RefNode, Name: p.Name}}
			},
			Handler: func(ctx context.Context, clusterID string, p queryNodesParams) (string, error) {
				if d.Nodes == nil {
					return "", errNotWired("节点指标")
				}
				return queryNodes(ctx, d.Nodes, clusterID, p.Name)
			},
		}),
		toolkit.MustDefine(toolkit.Spec[queryCapacityParams]{
			Name: "query_capacity",
			Description: "容量预测，与容量页同一份：存储卷、节点内存、节点系统盘、集群按内存申请量还能放多少，各自现在用了多少、每周涨几个百分点、" +
				"照现在的涨法多久用满（eta：days 若干天后满 / already 已经满 / never 不涨或在降 / insufficient_data 数据不够、不预测 / " +
				"after_jump 最后一天刚跳上去、看不出是一次性的还是持续在涨，先不估）以及依据几天的数据（dataDays）；" +
				"nowPct 是现在的实时读数（nowSource=live，与节点页同一个；daily_max 是没有实时读数时今天的最大值）；" +
				"jumps 是一次性的跳变（哪天、涨或降了几个百分点，live 表示今天之内降下来的），不算进每周涨多少；" +
				"first 是最先用满的那一项。问「哪个节点的磁盘最快满」「还剩几天」时用它；数据不够的如实说没法预测，不要自己推算。",
			Permission:  toolkit.PermMetricsRead,
			Sensitivity: toolkit.S0Shape,
			Handler: func(ctx context.Context, clusterID string, _ queryCapacityParams) (string, error) {
				if d.Capacity == nil {
					return "", errNotWired("容量预测")
				}
				return queryCapacity(ctx, d.Capacity, clusterID)
			},
		}),
	}
}

type nodeDisk struct {
	Mount      string  `json:"mount"`
	UsagePct   float64 `json:"usagePct"`
	TotalBytes int64   `json:"totalBytes"`
	AvailBytes int64   `json:"availBytes"`
}

type nodeForModel struct {
	Name             string     `json:"name"`
	Role             string     `json:"role"`
	Status           string     `json:"status"`
	CPUPct           float64    `json:"cpuPct"`
	CPULoadPerCore   *float64   `json:"cpuLoadPerCore"`
	MemoryPct        float64    `json:"memoryPct"`
	MemoryTotalBytes int64      `json:"memoryTotalBytes"`
	PrimaryDisk      *nodeDisk  `json:"primaryDisk"`
	OtherDisks       []nodeDisk `json:"otherDisks,omitempty"`
	CPUTempC         float64    `json:"cpuTempC"`
	Pods             int        `json:"pods"`
	// NIC 物理网卡最近断过没有（与节点页同一份）
	NIC nicForModel `json:"nic"`
	// Unavailable 这一轮没采到的部分（cpu / memory / disk …）：对应的数不是真实读数
	Unavailable []string `json:"unavailable,omitempty"`
}

type nicForModel struct {
	State       model.NICState `json:"state"`
	WindowHours int            `json:"windowHours,omitempty"`
	Drops       *int           `json:"drops"` // 不知道时为 null，⛔ 不给 0
	NICs        []nicItem      `json:"nics"`
}

type nicItem struct {
	Name           string         `json:"name"`
	State          model.NICState `json:"state"`
	Drops          *int           `json:"drops"`
	LastDropAt     *time.Time     `json:"lastDropAt,omitempty"`
	LastDropBefore *time.Time     `json:"lastDropBefore,omitempty"` // 时刻只知道在 lastDropAt 与它之间
	CountedFrom    *time.Time     `json:"countedFrom,omitempty"`
}

func nicOf(v model.NodeNICView) nicForModel {
	drops := func(s model.NICState, n int) *int {
		if s == model.NICUnknown || s == "" {
			return nil
		}
		return &n
	}
	out := nicForModel{State: v.State, WindowHours: v.WindowHours, Drops: drops(v.State, v.Drops), NICs: make([]nicItem, 0, len(v.NICs))}
	for _, n := range v.NICs {
		out.NICs = append(out.NICs, nicItem{Name: n.Name, State: n.State, Drops: drops(n.State, n.Drops), LastDropAt: n.LastDropAt, LastDropBefore: n.LastDropBefore, CountedFrom: n.CountedFrom})
	}
	return out
}

// noNodeReadings 一台节点都没有读数时说的话
const noNodeReadings = "没有节点读数：各节点的 CPU、内存、磁盘、温度现在多少都不知道，⛔ 不要当成 0。多半是节点上采集读数的程序没在跑，或刚装好还没采到"

func queryNodes(ctx context.Context, src NodeMetricsReader, clusterID, name string) (string, error) {
	views, err := src.ListNodeMetricsViews(ctx, clusterID)
	if errors.Is(err, model.ErrSnapshotNotReady) {
		return "", fmt.Errorf("%w：%s", ErrNoClusterData, clusterID)
	}
	if err != nil {
		return "", fmt.Errorf("读节点指标失败: %w", err)
	}
	raw := make([]metrics.NodeMetrics, len(views))
	for i := range views {
		raw[i] = views[i].NodeMetrics
	}
	out := map[string]any{}
	if i := metrics.MostMemoryUsed(raw); i >= 0 {
		out["mostMemoryUsed"] = map[string]any{"name": raw[i].NodeName, "memoryPct": raw[i].Memory.UsagePct}
	}
	if len(views) == 0 {
		out["note"], name = noNodeReadings, "" // 点名问的那一台也不是「没有这个节点」
	}
	nodes := make([]nodeForModel, 0, len(views))
	for i := range views {
		if name != "" && views[i].NodeName != name {
			continue
		}
		nodes = append(nodes, nodeOf(&views[i]))
	}
	if name != "" && len(nodes) == 0 {
		return "", fmt.Errorf("%w：没有节点 %s", toolkit.ErrInvalidParams, name)
	}
	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].MemoryPct > nodes[j].MemoryPct })
	out["nodes"] = nodes
	if sum, err := src.GetInfraSummary(ctx, clusterID); err == nil && sum != nil {
		out["summary"] = map[string]any{"totalNodes": sum.TotalNodes, "onlineNodes": sum.OnlineNodes, "avgCpuPct": sum.AvgCPUPct,
			"avgMemPct": sum.AvgMemPct, "diskPct": sum.DiskPct, "maxCpuTemp": sum.MaxCPUTemp}
	}
	return marshal(out)
}

func nodeOf(v *model.NodeMetricsView) nodeForModel {
	n := nodeForModel{Name: v.NodeName, Role: v.Role, Status: v.Status.Code, CPUPct: v.CPU.UsagePct, CPULoadPerCore: v.CPULoadPerCore,
		MemoryPct: v.Memory.UsagePct, MemoryTotalBytes: v.Memory.TotalBytes, CPUTempC: v.Temperature.CPUTempC, Pods: v.Pods, NIC: nicOf(v.NIC), Unavailable: v.Unavailable}
	for i, d := range v.Disks {
		disk := nodeDisk{Mount: d.MountPoint, UsagePct: d.UsagePct, TotalBytes: d.TotalBytes, AvailBytes: d.AvailBytes}
		if v.PrimaryDiskIndex != nil && *v.PrimaryDiskIndex == i {
			n.PrimaryDisk = &disk
			continue
		}
		n.OtherDisks = append(n.OtherDisks, disk)
	}
	return n
}

type capacityItem struct {
	Key             string            `json:"key"`
	Kind            string            `json:"kind"`
	Subject         string            `json:"subject"`
	Mount           string            `json:"mount,omitempty"`
	NowPct          float64           `json:"nowPct"`
	NowSource       string            `json:"nowSource"`
	FullPct         float64           `json:"fullPct"`
	WeeklyGrowthPct *float64          `json:"weeklyGrowthPct"`
	DataDays        int               `json:"dataDays"`
	Eta             model.CapacityEta `json:"eta"`
	// Jumps 一次性的跳变（不算进涨速）
	Jumps []model.CapacityJump `json:"jumps,omitempty"`
}

func queryCapacity(ctx context.Context, src CapacityReader, clusterID string) (string, error) {
	page, err := src.Forecasts(ctx, clusterID)
	if err != nil {
		return "", fmt.Errorf("读容量预测失败: %w", err)
	}
	items := make([]capacityItem, 0, len(page.Items))
	first := page.Summary.First
	hidden := hiddenOf(ctx)
	visible := page.Items
	if !hidden.IsEmpty() {
		// 名单命名空间里的卷在读到时就去掉，「最先用完的」按留下的重新认
		visible = slices.DeleteFunc(slices.Clone(page.Items), func(it model.CapacityForecast) bool { return hidden.HasNamespace(it.Subject.Namespace) })
		if len(visible) != len(page.Items) {
			first = model.FirstToRunOut(visible)
		}
	}
	for _, it := range visible {
		subject := it.Subject.Name
		if it.Subject.Namespace != "" {
			subject = it.Subject.Namespace + "/" + it.Subject.Name
		}
		items = append(items, capacityItem{Key: it.Key, Kind: it.Kind, Subject: subject, Mount: it.Mount, NowPct: it.NowPct, NowSource: it.NowSource, FullPct: it.FullPct,
			WeeklyGrowthPct: it.WeeklyGrowthPct, DataDays: it.Days, Eta: it.Eta, Jumps: it.Jumps})
	}
	p := page.Params
	return marshal(map[string]any{
		"computedAt": page.ComputedAt, "first": first, "items": items,
		"basis": map[string]any{"historyDays": p.HistoryDays, "minDays": p.MinDays, "horizonDays": p.HorizonDays, "diskFullPct": p.DiskFullPct,
			"jumpMinPct": p.JumpMinPct, "jumpFactor": p.JumpFactor},
		"requestedMemoryPct": page.Summary.RequestedPct,
	})
}
