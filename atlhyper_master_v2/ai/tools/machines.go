package tools

import (
	"context"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

// MachineReader 基础设施页「不在集群里的机器」与一台的详情（service.Query 满足）
type MachineReader interface {
	ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	GetMachine(ctx context.Context, id string) (*model.MachineDetail, error)
}

type queryMachinesParams struct {
	Name string `json:"name,omitempty" jsonschema:"只看这一台；不填为全部"`
}

// machineTool 不在 K8s 里的机器
func machineTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryMachinesParams]{
		Name: "query_machines",
		Description: "不在这个集群里、归在它下面一起看的机器（虚拟机、裸机、开发机），与基础设施页「不在集群里的机器」同一份：系统、核数与内存、CPU、内存、磁盘的使用率、最近一次收到数据的时刻、现在怎样。" +
			"它们不是 K8s 的节点，上面没有 Pod，⛔ 不要建议封锁、排空，也不算在集群的合计里。" +
			"state：ok 有数据 / silent 没有声音（好一阵没有数据：可能关机了、断网了，或监控程序停了，从这里分不出来）/ off 没有声音，但它平时就会关机 / waiting 登记了、还没有收到过数据 / unknown 集群的 Station 没有来取，说不出它有没有声音。" +
			"没有声音时 cpuPct、memoryPct 为 null（不知道，⛔ 不当成 0），diskPct 是最后一次的。" +
			"填 name 看一台时另给：各块磁盘、CPU 温度、网卡最近断过没有、硬件要注意的项、最近几次没有声音各多久。",
		Mentions:    []toolkit.Mention{{Tools: []string{"query_nodes"}, Text: "集群自己的节点用 %s。"}},
		Permission:  toolkit.PermMetricsRead,
		Sensitivity: toolkit.S0Shape,
		Handler: func(ctx context.Context, clusterID string, p queryMachinesParams) (string, error) {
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
}

type machineDetailForModel struct {
	machineForModel
	Disks    []nodeDisk             `json:"disks,omitempty"`
	CPUTempC *float64               `json:"cpuTempC,omitempty"` // 没有温度读数时不带
	NIC      *nicForModel           `json:"nic,omitempty"`
	Hardware model.HardwareFindings `json:"hardware"`
	Silences []model.MachineSilence `json:"silences"`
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
	out := machineDetailForModel{machineForModel: machineOf(&detail.Machine), Hardware: detail.Hardware, Silences: detail.Silences}
	if n := detail.Node; n != nil {
		for _, disk := range n.Disks {
			out.Disks = append(out.Disks, nodeDisk{Mount: disk.MountPoint, UsagePct: disk.UsagePct, TotalBytes: disk.TotalBytes, AvailBytes: disk.AvailBytes})
		}
		if n.Temperature.CPUTempC > 0 && !slices.Contains(n.Unavailable, metrics.SectionTemperature) {
			out.CPUTempC = &n.Temperature.CPUTempC
		}
		nic := nicOf(n.NIC)
		out.NIC = &nic
	}
	return marshal(out)
}

func machineOf(m *model.MachineView) machineForModel {
	out := machineForModel{Name: m.Name, State: m.State, OS: m.OS, CPUCores: m.CPUCores, MemoryBytes: m.MemoryBytes, CPUPct: m.CPUPct, MemoryPct: m.MemoryPct, DiskPct: m.DiskPct,
		LastSeenAt: m.LastSeenAt, SilentSince: m.SilentSince, SometimesOff: m.SometimesOff}
	if m.State == model.MachineOK {
		out.Status = m.Status.Code
	}
	return out
}
