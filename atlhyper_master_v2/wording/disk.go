package wording

import (
	"fmt"
	"strings"
)

// SizeText 字节写成 GiB、TiB，留一位小数，整的不带「.0」；与页面同一个写法
func SizeText(bytes int64) string {
	v, unit := float64(max(bytes, 0)), "B"
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB", "PiB"} {
		if v < 1024 {
			break
		}
		v, unit = v/1024, next
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + " " + unit
}

// DiskCopy 一台节点或机器上的一块盘快满了时的说法；页面用同样的几段
type DiskCopy struct {
	Filling string // {host} {mount}
	Left    string // {left} {pct}
	Days    string // {n} 照现在的速度几天后满
	Freed   string // 腾出地方了
	Gone    string // 盘拔走了、机器没有了
}

var zhDisk = DiskCopy{
	Filling: "{host} 的盘 {mount} 快满了",
	Left:    "还剩 {left}（{pct}%）",
	Days:    "照现在的速度约 {n} 天后写满",
	Freed:   "盘腾出地方了",
	Gone:    "这块盘已经不在这台机器上了",
}

var jaDisk = DiskCopy{
	Filling: "{host} のディスク {mount} がまもなく満杯になります",
	Left:    "残り {left}（{pct}%）",
	Days:    "今の増え方のままなら約 {n} 日で満杯になります",
	Freed:   "ディスクに空きができました",
	Gone:    "このディスクはもうこのマシンにありません",
}

var enDisk = DiskCopy{
	Filling: "Disk {mount} on {host} is running out of space",
	Left:    "{left} ({pct}%) left",
	Days:    "full in about {n} days at the current growth",
	Freed:   "the disk has room again",
	Gone:    "the disk is no longer on this machine",
}
