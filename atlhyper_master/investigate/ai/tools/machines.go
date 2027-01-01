package tools

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// MachineReader 基础设施页「不在集群里的机器」与一台的详情（service.Query 满足）
type MachineReader interface {
	ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	GetMachine(ctx context.Context, id string) (*model.MachineDetail, error)
}

type queryMachinesParams struct {
	Name      string `json:"name,omitempty" jsonschema:"只看这一台；不填为全部"`
	TimeRange string `json:"time_range,omitempty" jsonschema:"看过去的走势：最近多久，如 7d、30d、90d、365d；要同时给 name。不给为现在的读数。与 start / end 只给一种"`
	Start     string `json:"start,omitempty" jsonschema:"过去某一段的起点（带时区偏移的 RFC 3339），与 end 成对给，最早一年前"`
	End       string `json:"end,omitempty" jsonschema:"那一段的终点"`
}

// machineTool 不在 K8s 里的机器
func machineTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryMachinesParams]{
		Name: "query_machines",
		Description: "不在这个集群里、归在它下面一起看的机器（虚拟机、裸机、开发机），与基础设施页「不在集群里的机器」同一份：系统、核数与内存、CPU、内存、磁盘的使用率、最近一次收到数据的时刻、现在怎样。" +
			"它们不是 K8s 的节点，上面没有 Pod，⛔ 不要建议封锁、排空，也不算在集群的合计里。" +
			"state：ok 有数据 / silent 没有声音（好一阵没有数据：可能关机了、断网了，或监控程序停了，从这里分不出来）/ off 没有声音，但它平时就会关机 / waiting 登记了、还没有收到过数据 / unknown 集群的 Station 没有来取，说不出它有没有声音。" +
			"没有声音时 cpuPct、memoryPct 为 null（不知道，⛔ 不当成 0），diskPct 是最后一次的。" +
			"scripts 是上面的脚本：own 客户自己加的几个，failed 失败的几个，late 没按时跑的几个；null = 还没有看到过。" +
			"填 name 看一台时另给：各块磁盘、CPU 温度、网卡最近断过没有、硬件要注意的项、盘自己记着的健康（health）、最近几次没有声音各多久，与每个脚本怎样（kind：timer systemd 定时器 / cron 前面加了 atlhyper-run 的）。" +
			"脚本的 state：failed 最近一次失败了 / late 过了该跑的时刻还没有跑 / running 正在跑 / ok / paused 定时器停着 / unknown 不知道成没成 / never 还没有看到它跑过；" +
			"定时器的没有 seconds、exitCode（不知道，⛔ 不当成 0）；everySeconds 平时隔多久跑一次，是从最近几次推出来的。系统自带的只列有事的。" +
			"还有上面的 Docker 容器：state running / stopped（停着，还没有删掉）/ unknown；alerting = 平时一直开着的停了、算出了事，是自己退出的还是有人停的分不出来；whyQuiet 是停了却不算出了事的原因。" +
			"docker 说看不看得到它的 Docker：ok / off 没有选要收 / missing 没有 Docker / denied 用不了 / waiting 还没有数据 / gone 有过、现在没有了（多半是 Docker 停了）。" +
			hostHealthNote + hostHistoryNote +
			"还有跑在上面的服务（应用用 OpenTelemetry 送来链路的），最近一天的；namespace 以 _outside 开头，与集群里同名的服务是两个。",
		Mentions:    []toolkit.Mention{{Tools: []string{"query_nodes"}, Text: "集群自己的节点用 %s。"}, {Tools: []string{"query_logs"}, Text: "它的日志用 %s，填 machine。"}, {Tools: []string{"query_service"}, Text: "上面某个服务的详情用 %s，namespace 与 name 照这里写的填。"}},
		Permission:  toolkit.PermMetricsRead,
		Sensitivity: toolkit.S0Shape,
		Handler: func(ctx context.Context, clusterID string, p queryMachinesParams) (string, error) {
			if span := (spanParams{p.TimeRange, p.Start, p.End}); !span.empty() {
				node := p.Name
				if node != "" {
					node = machine.HostID(node)
				}
				return hostHistory(ctx, d, clusterID, node, p.Name, span, time.Now())
			}
			if d.Machines == nil {
				return "", errNotWired("不在集群里的机器")
			}
			return queryMachines(ctx, d.Machines, clusterID, p.Name)
		},
	})
}

type machineForModel struct {
	Name         string             `json:"name"`
	State        model.MachineState `json:"state"`
	Status       string             `json:"status,omitempty"` // 有数据时：memory_tight / disk / ok
	OS           string             `json:"os,omitempty"`
	CPUCores     int                `json:"cpuCores,omitempty"`
	MemoryBytes  int64              `json:"memoryTotalBytes,omitempty"`
	CPUPct       *float64           `json:"cpuPct"`
	MemoryPct    *float64           `json:"memoryPct"`
	DiskPct      *float64           `json:"diskPct"`
	LastSeenAt   *string            `json:"lastSeenAt"`
	SilentSince  *string            `json:"silentSince,omitempty"`
	SometimesOff bool               `json:"sometimesOff,omitempty"`

	Scripts    *model.MachineScriptCounts    `json:"scripts"`
	Containers *model.MachineContainerCounts `json:"containers"`
	Docker     model.MachineDockerState      `json:"docker"`
	// Lacks 因为是 Mac 而没有、收不了的几样：不是断了
	Lacks *model.MachineLacks `json:"notOnThisSystem,omitempty"`
}

type machineDetailForModel struct {
	machineForModel
	Disks    []nodeDisk             `json:"disks,omitempty"`
	CPUTempC *float64               `json:"cpuTempC,omitempty"` // 没有温度读数时不带
	NIC      *nicForModel           `json:"nic,omitempty"`
	Hardware model.HardwareFindings `json:"hardware"`
	Health   *hostHealthForModel    `json:"health,omitempty"` // 没有读数的机器不带
	Silences []model.MachineSilence `json:"silences"`
	// ScriptList 系统自带的只列有事的
	ScriptList    []scriptForModel    `json:"scriptList"`
	ContainerList []containerForModel `json:"containerList"`
	// LogDrop 最近一小时超过每分钟的上限、没有存下来的日志；没有的不带
	LogDrop *model.MachineLogDrop `json:"logDrop,omitempty"`
	// Services 跑在上面的服务；AppDrops 应用送来的最近一小时超过上限、没有存下来的，有它时请求数比真的少
	Services []machineServiceForModel `json:"services"`
	AppDrops []model.MachineAppDrop   `json:"appDrops,omitempty"`
}

type machineServiceForModel struct {
	Namespace   string   `json:"namespace"`
	Name        string   `json:"name"`
	Environment string   `json:"environment,omitempty"`
	RPS         *float64 `json:"rps,omitempty"` // 最近 15 分钟没有请求时不带，⛔ 不当成 0
	ErrorPct    *float64 `json:"errorPct,omitempty"`
	P95Ms       *float64 `json:"p95Ms,omitempty"`
	LastSeenAt  string   `json:"lastSeenAt"`
	AlsoOn      []string `json:"alsoOn,omitempty"` // 同一个服务另外还跑在哪几台上：数是合起来的
}

func machineServicesOf(list []model.MachineService) []machineServiceForModel {
	out := []machineServiceForModel{}
	for i := range list {
		s := &list[i]
		one := machineServiceForModel{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment, LastSeenAt: s.LastSeenAt, AlsoOn: s.AlsoOn}
		if s.Traced {
			one.RPS, one.ErrorPct, one.P95Ms = &s.RPS, &s.ErrorPct, &s.P95Ms
		}
		out = append(out, one)
	}
	return out
}

// maxContainersForModel 容器最多列几个：算出了事的在前
const maxContainersForModel = 60

type containerForModel struct {
	Name          string               `json:"name"`
	Image         string               `json:"image,omitempty"`
	Project       string               `json:"project,omitempty"`
	State         model.ContainerState `json:"state"`
	UptimeSeconds *int64               `json:"uptimeSeconds,omitempty"`
	StoppedAt     *string              `json:"stoppedAt,omitempty"`
	CPUPct        *float64             `json:"cpuPct,omitempty"` // 占整台机器
	MemoryBytes   *int64               `json:"memoryBytes,omitempty"`
	Restarts      int64                `json:"restarts"`
	Alerting      bool                 `json:"alerting,omitempty"`
	WhyQuiet      string               `json:"whyQuiet,omitempty"`
}

func containersOf(list []model.MachineContainer) []containerForModel {
	out := []containerForModel{}
	for _, c := range list[:min(len(list), maxContainersForModel)] {
		out = append(out, containerForModel{Name: c.Name, Image: c.Image, Project: c.Project, State: c.State, UptimeSeconds: c.UptimeSeconds, StoppedAt: c.StoppedAt,
			CPUPct: c.CPUPct, MemoryBytes: c.MemoryBytes, Restarts: c.Restarts, Alerting: c.Alerting, WhyQuiet: c.WhyQuiet})
	}
	return out
}

type scriptForModel struct {
	Kind         string            `json:"kind"`
	Name         string            `json:"name"`
	User         string            `json:"user,omitempty"`
	Builtin      bool              `json:"builtin,omitempty"`
	State        model.ScriptState `json:"state"`
	LastStartAt  *string           `json:"lastStartAt,omitempty"`
	Seconds      *int64            `json:"seconds,omitempty"`
	ExitCode     *int              `json:"exitCode,omitempty"`
	UsualSeconds *int64            `json:"usualSeconds,omitempty"`
	EverySeconds *int64            `json:"everySeconds,omitempty"`
	ExpectedAt   *string           `json:"expectedAt,omitempty"` // 该跑的时刻
	Failures     int               `json:"failures"`             // 最近跑完的 runs 次里失败了几次
	Runs         int               `json:"runs"`
}

func scriptsOf(list []model.MachineScript) []scriptForModel {
	out := []scriptForModel{}
	for _, s := range list {
		if s.Builtin && s.State != model.ScriptFailed {
			continue
		}
		out = append(out, scriptForModel{Kind: s.Kind, Name: s.Name, User: s.User, Builtin: s.Builtin, State: s.State, LastStartAt: s.LastStartAt, Seconds: s.Seconds, ExitCode: s.ExitCode,
			UsualSeconds: s.UsualSeconds, EverySeconds: s.EverySeconds, ExpectedAt: s.ExpectedAt, Failures: s.Failures, Runs: s.Runs})
	}
	return out
}

func queryMachines(ctx context.Context, src MachineReader, clusterID, name string) (string, error) {
	list, err := src.ListMachines(ctx, clusterID)
	if err != nil {
		return "", fmt.Errorf("读不在集群里的机器失败: %w", err)
	}
	if name == "" {
		out := make([]machineForModel, 0, len(list.Machines))
		for i := range list.Machines {
			out = append(out, machineOf(&list.Machines[i]))
		}
		return marshal(map[string]any{"machines": out, "silent": list.Silent, "intake": list.Intake})
	}
	at := slices.IndexFunc(list.Machines, func(m model.MachineView) bool { return m.Name == name })
	if at < 0 {
		return "", fmt.Errorf("%w：没有不在集群里的机器 %s", toolkit.ErrInvalidParams, name)
	}
	detail, err := src.GetMachine(ctx, list.Machines[at].ID)
	if err != nil {
		return "", fmt.Errorf("读机器 %s 失败: %w", name, err)
	}
	if detail == nil {
		return "", fmt.Errorf("%w：没有不在集群里的机器 %s", toolkit.ErrInvalidParams, name)
	}
	out := machineDetailForModel{machineForModel: machineOf(&detail.Machine), Hardware: detail.Hardware, Silences: detail.Silences, ScriptList: scriptsOf(detail.Scripts), ContainerList: containersOf(detail.Containers), LogDrop: detail.LogDrop,
		Services: machineServicesOf(detail.Apps.Services), AppDrops: detail.Apps.Drops}
	if n := detail.Node; n != nil {
		for i := range n.Volumes {
			out.Disks = append(out.Disks, diskOf(&n.Volumes[i]))
		}
		if n.Temperature.CPUTempC > 0 && !slices.Contains(n.Unavailable, metrics.SectionTemperature) {
			out.CPUTempC = &n.Temperature.CPUTempC
		}
		nic := nicOf(n.NIC)
		out.NIC, out.Health = &nic, hostHealthOf(&n.Health, true)
	}
	return marshal(out)
}

func machineOf(m *model.MachineView) machineForModel {
	out := machineForModel{Name: m.Name, State: m.State, OS: m.OS, CPUCores: m.CPUCores, MemoryBytes: m.MemoryBytes, CPUPct: m.CPUPct, MemoryPct: m.MemoryPct, DiskPct: m.DiskPct,
		LastSeenAt: m.LastSeenAt, SilentSince: m.SilentSince, SometimesOff: m.SometimesOff, Scripts: m.Scripts, Containers: m.Containers, Docker: m.Docker}
	if m.Lacks.Why != model.LacksNothing {
		out.Lacks = &m.Lacks
	}
	if m.State == model.MachineOK {
		out.Status = m.Status.Code
	}
	return out
}
