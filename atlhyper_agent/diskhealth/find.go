package diskhealth

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const sectorBytes = 512 // /sys 里的扇区一律是 512，与盘自己的无关

var (
	nvmeDisk       = regexp.MustCompile(`^nvme\d+n\d+$`)
	nvmeController = regexp.MustCompile(`^nvme\d+$`)
	scsiDisk       = regexp.MustCompile(`^sd[a-z]+$`)
	// cephVolume Ceph 映射过来的存储卷（多半是给 Pod 用的）：数据在别的机器的盘上，它自己没有健康可说。
	// 别的网络盘（nbd、drbd）在 /sys 的 virtual 下面，与 LVM、软 RAID 一起跳过；只有它在自己的 rbd 总线下面，要按名字认
	cephVolume = regexp.MustCompile(`^rbd\d+$`)
)

// drive 从 /sys 看到的一块盘
type drive struct {
	Disk
	path      string // 问它要打开哪个设备文件
	suspended bool   // 内核已经让它睡下：打开设备文件就会叫醒
	written   uint64 // 开机以来写了多少字节
}

// findDrives 列出真的盘：分区、LVM、软 RAID、loop、网络映射来的卷（Ceph、nbd、drbd）都不算。只看 /sys，一块盘都不碰
func findDrives(p Places) ([]drive, error) {
	entries, err := os.ReadDir(filepath.Join(p.Sys, "block"))
	if err != nil {
		return nil, err
	}
	var out []drive
	controllers := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if cephVolume.MatchString(name) {
			continue
		}
		dir, err := filepath.EvalSymlinks(filepath.Join(p.Sys, "block", name))
		if err != nil {
			continue // 刚拔掉
		}
		isNVMe := nvmeDisk.MatchString(name)
		if !isNVMe && slices.Contains(strings.Split(dir, "/"), "virtual") {
			continue
		}
		d := drive{Disk: Disk{Device: name, Kind: SSD, Bytes: number(dir, "size") * sectorBytes}}
		if d.Bytes == 0 || strings.HasPrefix(name, "nvme") && !isNVMe { // 空的读卡器；nvme0c0n1 是同一块盘的另一条路
			continue
		}
		if text(dir, "queue/rotational") == "1" {
			d.Kind = HDD
		}
		d.Used, d.written = usedSoFar(text(dir, "stat"))
		device := filepath.Join(dir, "device")
		d.suspended = text(device, "power/runtime_status") == "suspended"
		if isNVMe {
			controller := controllerOf(device)
			if controllers[controller] {
				continue // 一块盘分成了几个，健康只有一份
			}
			controllers[controller] = true
			d.Kind = NVMe
			d.Model = text(controller, "model")
			d.path = filepath.Join(p.Dev, filepath.Base(controller))
			switch transport := text(controller, "transport"); {
			case controller == "" || transport == "":
				d.Unread = NotSupported
			case transport != "pcie":
				d.Unread = OverNetwork
			}
		} else {
			d.Model = text(device, "model")
			d.path = filepath.Join(p.Dev, name)
			switch {
			case strings.Contains(dir, "/usb"):
				d.Unread = OverUSB
			case !scsiDisk.MatchString(name) || text(device, "vendor") != "ATA": // SATA 盘的这一格由内核写成 ATA
				d.Unread = NotSupported
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// controllerOf 这个 NVMe 盘归哪个控制器；有几条路的，随便哪一条都答得出
func controllerOf(device string) string {
	dir, err := filepath.EvalSymlinks(device)
	if err != nil {
		return ""
	}
	if nvmeController.MatchString(filepath.Base(dir)) {
		return dir
	}
	paths, _ := os.ReadDir(dir)
	for _, path := range paths {
		if nvmeController.MatchString(path.Name()) {
			if controller, err := filepath.EvalSymlinks(filepath.Join(dir, path.Name())); err == nil {
				return controller
			}
		}
	}
	return ""
}

// usedSoFar 开机以来读、写、丢弃、刷新过几次与几个扇区。正在做的、花了多久的不要：没有人用也会变
func usedSoFar(stat string) (used string, written uint64) {
	fields := strings.Fields(stat)
	var kept []string
	for _, at := range []int{0, 2, 4, 6, 11, 13, 15} {
		if at < len(fields) {
			kept = append(kept, fields[at])
		}
	}
	if len(fields) > 6 {
		sectors, _ := strconv.ParseUint(fields[6], 10, 64)
		written = sectors * sectorBytes
	}
	return strings.Join(kept, " "), written
}

func text(dir, name string) string {
	if dir == "" {
		return ""
	}
	content, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(content))
}

func number(dir, name string) uint64 {
	n, _ := strconv.ParseUint(text(dir, name), 10, 64)
	return n
}
