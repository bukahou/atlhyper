package metrics

import (
	"regexp"
	"slices"
	"strings"
)

// 块设备的分区命名有两套规则，不能用一条正则概括：
//   - 基名以数字结尾的（nvme0n1、mmcblk0）用 "p<N>" 分隔：nvme0n1p2
//   - 基名以字母结尾的（sda、vdb）直接接数字：sda2
//
// 用一条 `.*?[a-z]` 之类的松正则会把 nvme0n1 自己切成 nvme0n + 1。
var (
	pPartition = regexp.MustCompile(`^(.+\d)p\d+$`)
	// 只对 sd/hd/vd/xvd 这几族用「字母基名 + 数字」的分区规则。
	// 不能用通用的 ^([a-z]+)\d+$ —— mmcblk0 是整盘不是分区，那条规则会把它切成 mmcblk。
	sdaPartition = regexp.MustCompile(`^((?:x?vd|sd|hd)[a-z]+)\d+$`)
)

// rootAlias 没有经过 initramfs 就启动的内核（云上的镜像常这样）把根分区叫 /dev/root，读写却记在真的设备名上
const rootAlias = "root"

// physicalDisk 真的盘：回环、内存盘、光驱、device-mapper 的卷不是
var physicalDisk = regexp.MustCompile(`^(?:(?:x?vd|sd|hd)[a-z]+|nvme\d+n\d+|mmcblk\d+)$`)

// foreignDevice 不是这台机器自己的盘：从网络上映射过来的（多半是给 Pod 用的存储卷，编号随挂载换），光驱、软驱，回环与内存盘
var foreignDevice = regexp.MustCompile(`^(?:rbd|nbd|drbd|sr|fd|loop|z?ram)\d`)

// OwnDisk 一块整盘是不是这台机器自己的（见 foreignDevice）；叠在别的盘上的一层（dm-N）底下那块另有一行，也不算。
// 更长的历史按盘存、按盘画时用
func OwnDisk(dev string) bool {
	return dev != "" && !foreignDevice.MatchString(dev) && !(&NodeDisk{Device: dev}).DeviceMapperVolume()
}

// PodVolumeMount 这个挂载点是不是 kubelet 给 Pod 挂的存储卷（<kubelet 的目录>/pods/<Pod 编号>/…）：Pod 换一次就换一个路径
func PodVolumeMount(path string) bool {
	_, rest, ok := strings.Cut(path, "/kubelet/pods/")
	return ok && strings.Contains(rest, "/volume")
}

// RootAlias 这块盘只写着 /dev/root，不知道真的是哪一块
func (d *NodeDisk) RootAlias() bool { return strings.TrimPrefix(d.Device, "/dev/") == rootAlias }

// RootBlockDevice 写着 /dev/root 的根分区在哪块整盘上：whole 是读写计数里出现过的整盘。
// 只有一块真的盘时就是它；有几块时看 /boot、/boot/efi 在哪一块上（云上的镜像与根分区是同一块）。认不出为空
func RootBlockDevice(disks []NodeDisk, whole []string) string {
	var found []string
	for _, dev := range whole {
		if physicalDisk.MatchString(dev) && !slices.Contains(found, dev) {
			found = append(found, dev)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	for i := range disks {
		if disks[i].MountPoint == "/boot" || disks[i].MountPoint == "/boot/efi" {
			if dev := BlockDevice(disks[i].Device); slices.Contains(found, dev) {
				return dev
			}
		}
	}
	return ""
}

// BlockDevice 设备名（可带 /dev/）→ 它所在的整盘：分区去掉分区号，device-mapper 的卷原样
func BlockDevice(dev string) string {
	dev = strings.TrimPrefix(dev, "/dev/")
	if dev == "" || (&NodeDisk{Device: dev}).DeviceMapperVolume() {
		return dev
	}
	if m := pPartition.FindStringSubmatch(dev); m != nil {
		return m[1]
	}
	if m := sdaPartition.FindStringSubmatch(dev); m != nil {
		return m[1]
	}
	return dev
}
