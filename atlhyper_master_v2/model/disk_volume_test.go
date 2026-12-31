package model

import (
	"testing"

	"AtlHyper/model_v3/metrics"
)

const gib = int64(1) << 30

// 数据盘只看多久会满与还剩多少，用了百分之几不算
func TestDataDiskLevel(t *testing.T) {
	day := func(d float64) *float64 { return &d }
	for _, c := range []struct {
		left float64
		days *float64
		want HardwareStatus
	}{
		{17.5, nil, HardwareGood}, {5, nil, HardwareGood}, {4.9, nil, HardwareWarn}, {2, nil, HardwareWarn}, {1.9, nil, HardwareCrit},
		{60, day(30), HardwareWarn}, {60, day(30.1), HardwareGood}, {60, day(7), HardwareCrit}, {60, day(7.1), HardwareWarn}, {4, day(6), HardwareCrit}, {1, day(200), HardwareCrit},
	} {
		if got := DataDiskLevel(c.left, c.days); got != c.want {
			t.Errorf("还剩 %v%%：得到 %s，应为 %s", c.left, got, c.want)
		}
	}
}

func volumeNode() *metrics.NodeMetrics {
	return &metrics.NodeMetrics{NodeName: "node-1", Disks: []metrics.NodeDisk{
		{Device: "/dev/sda2", MountPoint: "/", FSType: "ext4", TotalBytes: 500 * gib, AvailBytes: 80 * gib, UsagePct: 84, ReadBytesPerSec: 5, WriteBytesPerSec: 7},
		{Device: "/dev/sda3", MountPoint: "/home", FSType: "ext4", TotalBytes: 400 * gib, AvailBytes: 60 * gib, UsagePct: 85, ReadBytesPerSec: 5, WriteBytesPerSec: 7},
		{Device: "/dev/sdb1", MountPoint: "/media/alice/DATA", FSType: "ext4", TotalBytes: 8000 * gib, AvailBytes: 1400 * gib, UsagePct: 82.5, ReadBytesPerSec: 1},
		{Device: "/dev/sdb1", MountPoint: "/srv/hdd", FSType: "ext4", TotalBytes: 8000 * gib, AvailBytes: 1400 * gib, UsagePct: 82.5, ReadBytesPerSec: 1},
		{Device: "/dev/mapper/vg-db", MountPoint: "/db", FSType: "xfs", TotalBytes: 100 * gib, AvailBytes: 3 * gib, UsagePct: 97},
		{Device: "/dev/sda1", MountPoint: "/boot/efi", FSType: "vfat", TotalBytes: gib, AvailBytes: gib / 20, UsagePct: 95},
		{Device: "sr0"},
	}}
}

// 系统盘看用了多少，数据盘看还剩多少：同样用了八成多，一个要注意、一个不用
func TestNodeVolumesOf(t *testing.T) {
	list := NodeVolumesOf(volumeNode(), nil)
	want := []struct {
		mount string
		role  DiskRole
		tone  Tone
	}{{"/", DiskRoleSystem, ToneWarn}, {"/db", DiskRoleData, ToneWarn}, {"/home", DiskRoleData, ToneOK}, {"/srv/hdd", DiskRoleData, ToneOK}, {"/boot/efi", DiskRoleBoot, ToneCrit}}
	if len(list) != len(want) {
		t.Fatalf("%+v", list)
	}
	for i, w := range want {
		if got := list[i]; got.Mount != w.mount || got.Role != w.role || got.Tone != w.tone || got.Primary != (i == 0) || got.Outlook.State != CapacityEtaInsufficient {
			t.Errorf("第 %d 块：%+v，应为 %+v", i, got, w)
		}
	}
	if hdd := list[3]; len(hdd.OtherMounts) != 1 || hdd.OtherMounts[0] != "/media/alice/DATA" || hdd.SharesDevice || hdd.ReadBytesPerSec == nil || *hdd.ReadBytesPerSec != 1 {
		t.Errorf("挂在两处的：%+v", hdd)
	}
	if !list[0].SharesDevice || !list[2].SharesDevice {
		t.Error("/ 与 /home 在同一块盘上，读写是一起的")
	}
	if db := list[1]; db.ReadBytesPerSec != nil || db.IOAbsent != GaugeAbsentLVM {
		t.Errorf("LVM 的卷说不出读写：%+v", db)
	}
	if at := VolumeToName(list); at != 4 {
		t.Errorf("点名写最要紧的那块：%d", at)
	}
	if at := VolumeToName(list[:1]); at != -1 {
		t.Errorf("系统盘有自己的数，不点名：%d", at)
	}
}

// 照现在的速度快满了的数据盘，还剩很多也要注意；系统盘不看这个
func TestNodeVolumesOf_Outlook(t *testing.T) {
	days := 6.0
	list := NodeVolumesOf(volumeNode(), func(*metrics.DiskVolume) DiskOutlook {
		return DiskOutlook{State: CapacityEtaDays, Days: &days, FullAt: "2026-01-07"}
	})
	if list[0].Tone != ToneWarn || list[3].Tone != ToneCrit || list[3].Outlook.FullAt != "2026-01-07" {
		t.Errorf("%+v", list)
	}
}

// 没采到、还没有数时不说正常，也不给 0
func TestNodeVolumesOf_NoReading(t *testing.T) {
	nm := volumeNode()
	nm.Pending = []string{metrics.SectionDisks}
	if v := NodeVolumesOf(nm, nil)[0]; v.Tone != ToneWarn || v.ReadBytesPerSec != nil || v.IOAbsent != GaugeAbsentPending {
		t.Errorf("刚接上：用了多少照说，读写还没有：%+v", v)
	}
	nm.Unavailable = []string{metrics.SectionDisks}
	if v := NodeVolumesOf(nm, nil)[0]; v.Tone != ToneUnknown || v.IOAbsent != GaugeAbsentUnavailable {
		t.Errorf("没采到：%+v", v)
	}
}
