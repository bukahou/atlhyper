package aiops

import (
	"slices"
	"time"
)

// 自带检测「机器没有声音了」：不在 K8s 里的机器一段时间没有数据。几台同时停的算一起，主体是领头的那一台

// DetectorMachineSilent 与 model.DetectorMachineSilent 同一个值（model 引用本包，这里引不了它）
const DetectorMachineSilent = "machine_silent"

// EntityMachine 主体键里的类型：不在 K8s 里的机器。⛔ 不用 node：节点的那些操作、依赖关系对它都不成立
const EntityMachine = "machine"

// MachineEntityKey 一台不在 K8s 里的机器
func MachineEntityKey(name string) string { return EntityKey(ClusterScope, EntityMachine, name) }

// maxSilentNamed 说「哪几台」时点名几台
const maxSilentNamed = 3

// SilentMachines 没有声音的是哪几台
type SilentMachines struct {
	Names []string `json:"names"` // 按名字排，最多点名 maxSilentNamed 台
	Count int      `json:"count"`
	All   bool     `json:"all"` // 这个集群外面的机器全都没有声音，而且不止一台
	// Since 从什么时候起；LastSeenAt 最近一次收到数据，DiskPct 磁盘最后用了多少（只有一台时有，不知道为零、nil）
	Since      time.Time `json:"since"`
	LastSeenAt time.Time `json:"lastSeenAt,omitzero"`
	DiskPct    *float64  `json:"diskPct,omitempty"`
}

// Named 说哪几台：names 里的前几台
func (s SilentMachines) Named(names []string) SilentMachines {
	s.Count, s.Names = len(names), slices.Clone(names[:min(len(names), maxSilentNamed)])
	return s
}

// In 里面的时刻换到 loc
func (s *SilentMachines) In(loc *time.Location) *SilentMachines {
	if s == nil {
		return nil
	}
	out := *s
	out.Since = out.Since.In(loc)
	if !out.LastSeenAt.IsZero() {
		out.LastSeenAt = out.LastSeenAt.In(loc)
	}
	return &out
}

// MachineSilence 现在的一起：在哪个集群、领头的是哪一台
type MachineSilence struct {
	ClusterID string
	Lead      string
	SilentMachines
}
