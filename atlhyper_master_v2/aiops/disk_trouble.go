package aiops

import "strings"

// 自带检测「盘快满了」：节点的数据盘，与外面的机器的各块盘。节点的系统盘由「和平时比」看（disk_usage 的硬线）

// DetectorDiskFilling 与 model.DetectorKey 里的同一个值（model 引用本包，这里引不了它）
const DetectorDiskFilling = "disk_filling"

// 主体键里的类型：一台节点、一台外面的机器上的一块盘
const (
	EntityNodeDisk    = "node_disk"
	EntityMachineDisk = "machine_disk"
)

// DiskTarget 一块盘怎么叫：机器的名字接着挂载点，如 node-1/data；根分区是 node-1/
func DiskTarget(host, mount string) string {
	return MachineItemName(host, strings.TrimPrefix(mount, "/"))
}

// SplitDiskTarget 拆成机器与挂载点
func SplitDiskTarget(target string) (host, mount string) {
	host, rest := SplitMachineItem(target)
	return host, "/" + rest
}

// DiskTrouble 是哪台机器的哪块盘、还剩多少
type DiskTrouble struct {
	Host    string `json:"host"`
	Outside bool   `json:"outside"` // 不在 K8s 里的机器
	Mount   string `json:"mount"`
	Role    string `json:"role"` // system / data，与 model.DiskRole 同一套

	TotalBytes int64   `json:"totalBytes"`
	LeftBytes  int64   `json:"leftBytes"`
	LeftPct    float64 `json:"leftPct"`
	// Days 照现在的速度几天后满；说不出的为 nil
	Days *float64 `json:"days,omitempty"`
	// Over 不是因为腾出了地方才结束的：ItemOverGone（盘拔走了、机器没有了）
	Over string `json:"over,omitempty"`
}

// DiskOf 说的是一块盘时给出是哪一块；别的为 nil。主控重启之后只记得是哪一块
func (d *DetectorTrigger) DiskOf() *DiskTrouble {
	switch {
	case d == nil || d.Key != DetectorDiskFilling:
		return nil
	case d.Disk != nil:
		return d.Disk
	}
	host, mount := SplitDiskTarget(d.Target)
	return &DiskTrouble{Host: host, Mount: mount, Role: "data"}
}
