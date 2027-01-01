// same_disk.go 列表里哪些该列：同一块盘只列一项，已经拿掉的机器不再列。

package capacity

import (
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// MachineRegistry 登记着哪些不在 K8s 里的机器（machines.Service 满足）
type MachineRegistry interface {
	IsRegistered(clusterID, name string) bool
}

// SetMachines 接上登记表：吊销了的机器不再列。没接上时照存下的列
func (s *Service) SetMachines(m MachineRegistry) { s.machines = m }

// listed 这一项还该不该列：机器拿掉、盘拔走之后，它的数据还会在库里留几天。这一轮说不出还在不在的照列
func (s *Service) listed(clusterID string, item model.CapacityForecast, snap *cluster.ClusterSnapshot) bool {
	outside := item.Kind == model.CapacityKindMachineDisk || item.Kind == model.CapacityKindMachineDataDisk
	if outside && s.machines != nil && !s.machines.IsRegistered(clusterID, item.Subject.Name) {
		return false
	}
	if !isDataDisk(item.Kind) {
		return true
	}
	v, here := volumeOfItem(snap, item)
	return v != nil || !here
}

// sameSize 两处报的是不是同一个文件系统的大小：都来自 statfs，平均时只差浮点的零头
func sameSize(a, b int64) bool { return max(a-b, b-a) < 1<<20 }

// foldWholeDiskVolumes 用量其实是整块盘的卷（见 cluster.WholeDiskVolumes）不单独列：
// 它在某台节点列着的那块盘上时归到那一项；不在（另一块盘，没有自己的一项）时，同一块盘上的几个只留名字排第一的
func foldWholeDiskVolumes(items []model.CapacityForecast, snap *cluster.ClusterSnapshot) []model.CapacityForecast {
	whole := snap.WholeDiskVolumes()
	if len(whole) == 0 {
		return items
	}
	name := func(it model.CapacityForecast) string { return it.Subject.Namespace + "/" + it.Subject.Name }
	isWhole := func(it model.CapacityForecast) bool {
		_, ok := whole[name(it)]
		return ok && it.Kind == model.CapacityKindVolume
	}
	out := make([]model.CapacityForecast, 0, len(items))
	volumes := []model.CapacityForecast{}
	for _, it := range items {
		if isWhole(it) {
			volumes = append(volumes, it)
		} else {
			out = append(out, it)
		}
	}
	slices.SortFunc(volumes, func(a, b model.CapacityForecast) int { return strings.Compare(name(a), name(b)) })
	for _, v := range volumes {
		node := whole[name(v)]
		at := slices.IndexFunc(out, func(it model.CapacityForecast) bool {
			if !sameSize(it.CapacityBytes, v.CapacityBytes) {
				return false
			}
			if it.Kind == model.CapacityKindNodeDisk || it.Kind == model.CapacityKindNodeDataDisk {
				return node == "" || it.Subject.Name == node
			}
			return isWhole(it) && whole[name(it)] == node
		})
		if at < 0 {
			at, out = len(out), append(out, v)
		}
		out[at].DiskVolumes = append(out[at].DiskVolumes, name(v))
	}
	return out
}
