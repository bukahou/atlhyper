package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

type queryNodesParams struct {
	Name      string `json:"name,omitempty" jsonschema:"只看这个节点；不填为全部节点"`
	TimeRange string `json:"time_range,omitempty" jsonschema:"看过去的走势：最近多久，如 7d、30d、90d、365d；要同时给 name。不给为现在的读数。与 start / end 只给一种"`
	Start     string `json:"start,omitempty" jsonschema:"过去某一段的起点（带时区偏移的 RFC 3339），与 end 成对给，最早一年前"`
	End       string `json:"end,omitempty" jsonschema:"那一段的终点"`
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
				hostHealthNote + "点名看一个节点时每块盘另给型号、写了多少、温度、坏扇区等读到的数。" +
				"节点按内存使用率从高到低排，mostMemoryUsed 是内存用得最多的那个（总览「最吃紧的节点」同一个取法）；summary 是整个集群的平均与合计。" +
				hostHistoryNote +
				"问「哪个节点最吃紧」「节点的磁盘、温度」「节点的网络断过没有」「哪块盘要坏了、还能用多久」时用它。",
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
				if span := (spanParams{p.TimeRange, p.Start, p.End}); !span.empty() {
					return hostHistory(ctx, d, clusterID, p.Name, p.Name, span, time.Now())
				}
				if d.Nodes == nil {
					return "", errNotWired("节点指标")
				}
				return queryNodes(ctx, d.Nodes, clusterID, p.Name)
			},
		}),
		toolkit.MustDefine(toolkit.Spec[queryCapacityParams]{
			Name: "query_capacity",
			Description: "容量预测，与容量页同一份：存储卷、节点内存、节点系统盘、不在 K8s 里的机器的磁盘（machine_disk）、集群按内存申请量还能放多少，各自现在用了多少、每周涨几个百分点、" +
				"照现在的涨法多久用满（eta：days 若干天后满 / already 已经满 / never 不涨或在降 / insufficient_data 数据不够、不预测 / " +
				"after_jump 最后一天刚跳上去、看不出是一次性的还是持续在涨，先不估）以及依据几天的数据（dataDays）；" +
				"nowPct 是现在的实时读数（nowSource=live，与节点页同一个；daily_max 是没有实时读数时今天的最大值）；" +
				"jumps 是一次性的跳变（哪天、涨或降了几个百分点，live 表示今天之内降下来的），不算进每周涨多少；" +
				"first 是最先用满的那一项；" +
				"throttled 是整个集群里 CPU 被限流得最厉害的容器（最近一天，按占比从高到低；pct 是有活干的时间段里百分之几被限过，minutes 是合起来几分钟，占比高而没几分钟的多半只在启动时），" +
				"问「哪些容器被限流得最厉害」看这一份就够，不用一个个工作负载去查；memoryNearLimit 是内存一直贴着上限、再多用一点就会被终止的容器。" +
				"问「哪个节点的磁盘最快满」「还剩几天」时用它；数据不够的如实说没法预测，不要自己推算。",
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
	// 下面几样旧的结果里没有。AlsoMountedAt 同一块盘还挂在哪几处；Attention warn / crit = 要注意，空 = 不用
	AlsoMountedAt []string       `json:"alsoMountedAt,omitempty"`
	Role          model.DiskRole `json:"role"` // system 系统盘 / data 数据盘 / boot 启动分区
	LeftPct       float64        `json:"leftPct"`
	Attention     string         `json:"attention,omitempty"`
	// DaysToFull 照现在的速度几天后满；说不出（历史不够、不涨）的不带
	DaysToFull *float64 `json:"daysToFull,omitempty"`
	FullAt     string   `json:"fullAt,omitempty"`
}

func diskOf(v *model.NodeVolume) nodeDisk {
	out := nodeDisk{Mount: v.Mount, UsagePct: v.UsagePct, TotalBytes: v.TotalBytes, AvailBytes: v.AvailBytes, AlsoMountedAt: v.OtherMounts,
		Role: v.Role, LeftPct: math.Round(v.LeftPct*10) / 10, DaysToFull: v.Outlook.Days, FullAt: v.Outlook.FullAt}
	if v.NeedsAttention() {
		out.Attention = string(v.Level)
	}
	return out
}

type nodeForModel struct {
	Name             string     `json:"name"`
	Role             string     `json:"role"`
	Status           string     `json:"status"`
	CPUPct           *float64   `json:"cpuPct"` // 不知道时为 null，⛔ 不给 0
	CPULoadPerCore   *float64   `json:"cpuLoadPerCore"`
	MemoryPct        float64    `json:"memoryPct"`
	MemoryTotalBytes int64      `json:"memoryTotalBytes"`
	PrimaryDisk      *nodeDisk  `json:"primaryDisk"`
	OtherDisks       []nodeDisk `json:"otherDisks,omitempty"`
	CPUTempC         float64    `json:"cpuTempC"`
	Pods             int        `json:"pods"`
	// NIC 物理网卡最近断过没有（与节点页同一份）
	NIC    nicForModel         `json:"nic"`
	Health *hostHealthForModel `json:"health"`
	// Unavailable 这一轮没采到的部分（cpu / memory / disk …）：对应的数不是真实读数
	Unavailable []string `json:"unavailable,omitempty"`
	// CPUPending CPU 用量还没有数（刚接上，要两次采样才算得出）：过一会儿再查就有
	CPUPending bool `json:"cpuPending,omitempty"`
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
		one := nodeOf(&views[i])
		one.Health = hostHealthOf(&views[i].Health, name != "")
		nodes = append(nodes, one)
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
	n := nodeForModel{Name: v.NodeName, Role: v.Role, Status: v.Status.Code, CPULoadPerCore: v.CPULoadPerCore,
		MemoryPct: v.Memory.UsagePct, MemoryTotalBytes: v.Memory.TotalBytes, CPUTempC: v.Temperature.CPUTempC, Pods: v.Pods, NIC: nicOf(v.NIC), Unavailable: v.Unavailable, CPUPending: slices.Contains(v.Pending, metrics.SectionCPU)}
	if v.HasRates(metrics.SectionCPU) {
		n.CPUPct = &v.CPU.UsagePct
	}
	for i := range v.Volumes { // 一块盘一项，挂在几处的只算一次
		disk := diskOf(&v.Volumes[i])
		if v.Volumes[i].Primary {
			n.PrimaryDisk = &disk
			continue
		}
		n.OtherDisks = append(n.OtherDisks, disk)
	}
	return n
}
