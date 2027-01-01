package metrics

import "testing"

func TestPrimaryDiskIndex(t *testing.T) {
	cases := []struct {
		name  string
		disks []NodeDisk
		want  int
	}{
		{"根分区优先，即使更小", []NodeDisk{
			{MountPoint: "/data", TotalBytes: 4 << 40},
			{MountPoint: "/", TotalBytes: 64 << 30},
		}, 1},
		{"没有根分区取容量最大的已挂载分区", []NodeDisk{
			{MountPoint: "/boot/firmware", TotalBytes: 512 << 20},
			{MountPoint: "/var/lib", TotalBytes: 256 << 30},
		}, 1},
		{"没有挂载点的块设备不参与", []NodeDisk{
			{Device: "sda", TotalBytes: 8 << 40},
			{MountPoint: "/srv", TotalBytes: 32 << 30},
		}, 1},
		{"全都没有挂载点", []NodeDisk{{Device: "sda"}}, -1},
		{"没有盘", nil, -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := &NodeMetrics{Disks: c.disks}
			if got := m.PrimaryDiskIndex(); got != c.want {
				t.Errorf("PrimaryDiskIndex() = %d, want %d", got, c.want)
			}
			if d := m.GetPrimaryDisk(); (d == nil) != (c.want < 0) {
				t.Errorf("GetPrimaryDisk() = %v，与下标 %d 不一致", d, c.want)
			}
		})
	}
}

// LVM 等 device-mapper 卷：文件系统一侧叫 /dev/mapper/<卷名>，读写计数一侧叫 dm-N，名字对不上，取不到读写
func TestNodeDisk_DeviceMapperVolume(t *testing.T) {
	for dev, want := range map[string]bool{
		"/dev/mapper/vg0-root": true, "mapper/vg0-root": true, "dm-0": true, "/dev/dm-1": true,
		"/dev/sda2": false, "nvme0n1p2": false, "/dev/mmcblk0p2": false, "": false,
	} {
		if got := (&NodeDisk{Device: dev}).DeviceMapperVolume(); got != want {
			t.Errorf("%q：%v，want %v", dev, got, want)
		}
	}
}
