package metrics

import (
	"regexp"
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
