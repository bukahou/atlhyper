package query

import (
	"testing"

	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/metrics"
)

func band(lo, avg, hi float64) history.Band { return history.Band{Lo: lo, Avg: avg, Hi: hi, N: 60} }

// 一台机器一小时的各行拼成一份：温度只认 CPU 的传感器，挂在几处的盘只留一处，主磁盘与节点详情同一块，用量夹在 0–100
func TestMachineRowsHour(t *testing.T) {
	rows := &machineRows{}
	rows.add(machineCPU, "", band(-0.2, 12.345, 100.4))
	rows.add(machineMemory, "", band(40, 41, 42))
	rows.add(machineTemp, "cpu0", band(40, 55, 70))
	rows.add(machineTemp, "cpu1", band(45, 50, 91))
	rows.add(machineTemp, "nvme0", band(60, 95, 99))
	rows.add(machineMount, "/", band(50, 51, 52))
	rows.add(machineMount, "/var/lib/data", band(50, 51, 52))
	rows.add(machineMount, "/srv", band(80, 81, 82))
	rows.add(machineRead, "nvme0n1", band(1, 2.4, 3))
	rows.add(machineWrite, "nvme0n1", band(1, 2, 3))
	rows.add(machineWrite, "sda", band(7, 8, 9))
	rows.add(machineWrite, "sda1", band(7, 8, 9))
	facts := &machineFacts{memoryBytes: 16 << 30, chips: map[string]string{"cpu0": "coretemp", "cpu1": "k10temp", "nvme0": "nvme"}, disks: []metrics.NodeDisk{
		{MountPoint: "/var/lib/data", Device: "/dev/nvme0n1p2", TotalBytes: 100}, {MountPoint: "/", Device: "/dev/nvme0n1p2", TotalBytes: 100},
		{MountPoint: "/srv", Device: "/dev/sda1", TotalBytes: 900}, {MountPoint: "/gone", Device: "/dev/sdb1", TotalBytes: 1},
	}}
	h := rows.hour(3600, "node-1", facts)
	if h.CPU != (history.Band{Lo: 0, Avg: 12.3, Hi: 100, N: 60}) {
		t.Errorf("CPU = %+v", h.CPU)
	}
	if h.Temp != band(40, 55, 91) {
		t.Errorf("温度要取最热的 CPU 传感器，最高取各个里最高的：%+v", h.Temp)
	}
	if len(h.Mounts) != 2 || h.Mounts[0].Mount != "/" || h.Mounts[1].Mount != "/srv" || h.Mounts[1].Bytes != 900 {
		t.Errorf("同一块盘只留一处，没有读数的不列：%+v", h.Mounts)
	}
	if len(h.Disks) != 2 || !h.Disks[0].Primary || h.Disks[0].Device != "nvme0n1" || h.Disks[1].Primary || h.Disks[1].Device != "sda" || h.Disks[0].Read.Avg != 2 {
		t.Errorf("只留整盘，根分区那一块是主磁盘：%+v", h.Disks)
	}
	if !h.Load.IsZero() || !h.NetRx.IsZero() || h.MemoryBytes != 16<<30 {
		t.Errorf("没有读数的不编：%+v", h)
	}
}

// 给 Pod 用的存储卷不是这台机器的盘：挂载点、映射出来的设备都不存；根分区就在那种设备上的（没有自己的盘）照存
func TestMachineRowsHour_PodVolumes(t *testing.T) {
	const pod = "/var/lib/kubelet/pods/0000-1/volumes/kubernetes.io~csi/pvc-1/mount"
	rows := &machineRows{}
	for _, mount := range []string{"/", pod} {
		rows.add(machineMount, mount, band(50, 51, 52))
	}
	for _, dev := range []string{"sda", "dm-0", "rbd0"} {
		rows.add(machineWrite, dev, band(1, 2, 3))
	}
	h := rows.hour(3600, "node-1", &machineFacts{disks: []metrics.NodeDisk{
		{MountPoint: "/", Device: "/dev/sda1", TotalBytes: 100}, {MountPoint: pod, Device: "/dev/rbd0", TotalBytes: 5}}})
	if len(h.Mounts) != 1 || h.Mounts[0].Mount != "/" || len(h.Disks) != 1 || h.Disks[0].Device != "sda" {
		t.Errorf("分区 %+v，盘 %+v", h.Mounts, h.Disks)
	}
	h = rows.hour(3600, "node-2", &machineFacts{disks: []metrics.NodeDisk{{MountPoint: "/", Device: "/dev/rbd0", TotalBytes: 100}}})
	if len(h.Disks) != 2 || h.Disks[0].Device != "rbd0" || !h.Disks[0].Primary {
		t.Errorf("根分区所在的那块照存：%+v", h.Disks)
	}
}
