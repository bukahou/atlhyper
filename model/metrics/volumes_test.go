package metrics

import (
	"slices"
	"testing"
)

const gb = int64(1) << 30

func disk(device, mount, fs string, totalGB, availGB int64) NodeDisk {
	return NodeDisk{Device: device, MountPoint: mount, FSType: fs, TotalBytes: totalGB * gb, AvailBytes: availGB * gb, UsagePct: usedPct((totalGB-availGB)*gb, totalGB*gb)}
}

// 几块盘、各叫什么：名字后面带 * 的是系统盘，带 ~ 的是启动分区
func TestVolumesOf(t *testing.T) {
	cases := map[string]struct {
		disks []NodeDisk
		want  []string
	}{
		"一个分区挂在几处只算一块": {[]NodeDisk{
			disk("/dev/sdb1", "/media/alice/DATA", "ext4", 8000, 1400), disk("/dev/sdb1", "/srv/hdd", "ext4", 8000, 1400),
			disk("/dev/sda2", "/srv/ssd", "ext4", 500, 100), disk("/dev/sda2", "/", "ext4", 500, 100), disk("/dev/sda1", "/boot/efi", "vfat", 1, 1),
		}, []string{"/*", "/srv/hdd", "/boot/efi~"}},
		"LVM 的两个卷各是各的": {[]NodeDisk{
			disk("/dev/mapper/vg-root", "/", "xfs", 50, 10), disk("/dev/mapper/vg-data", "/data", "xfs", 500, 100),
		}, []string{"/*", "/data"}},
		"RAID 与普通分区": {[]NodeDisk{disk("/dev/md0", "/raid", "ext4", 4000, 100), disk("/dev/nvme0n1p2", "/", "ext4", 500, 100)}, []string{"/*", "/raid"}},
		"btrfs 的子卷共用一个分区": {[]NodeDisk{
			disk("/dev/sda2", "/home", "btrfs", 500, 100), disk("/dev/sda2", "/", "btrfs", 500, 100),
		}, []string{"/*"}},
		"网络盘、共享目录、内存盘不是这台机器的盘": {[]NodeDisk{
			disk("/dev/sda2", "/", "ext4", 500, 100), disk("nas:/export", "/mnt/nas", "nfs4", 8000, 10), disk("//nas/share", "/mnt/smb", "cifs", 8000, 10),
			disk("nas:/x", "/mnt/ssh", "fuse.sshfs", 8000, 10), disk("share", "/mnt/host", "9p", 8000, 10), disk("tmpfs", "/run", "tmpfs", 8, 1),
		}, []string{"/*"}},
		"用户态驱动读的 NTFS 是本机的":  {[]NodeDisk{disk("/dev/sda2", "/", "ext4", 500, 100), disk("/dev/sdc1", "/media/usb", "fuseblk", 1000, 100)}, []string{"/*", "/media/usb"}},
		"没有挂载点的块设备没有用量，不算一块": {[]NodeDisk{disk("/dev/sda2", "/", "ext4", 500, 100), {Device: "sr0"}}, []string{"/*"}},
		"放系统东西的分区也是系统盘": {[]NodeDisk{
			disk("/dev/sda2", "/", "ext4", 50, 10), disk("/dev/sda3", "/var", "ext4", 50, 10), disk("/dev/sdb1", "/var/lib/containerd", "xfs", 50, 10),
			disk("/dev/sdc1", "/var/lib/kubelet", "xfs", 50, 10), disk("/dev/sdd1", "/var/lib/postgresql", "xfs", 50, 10),
		}, []string{"/*", "/var*", "/var/lib/containerd*", "/var/lib/kubelet*", "/var/lib/postgresql"}},
		"没有根分区时最大的那个当系统盘，网络盘再大也不是": {[]NodeDisk{
			disk("/dev/sda3", "/etc/hosts", "ext4", 100, 10), disk("/dev/sdb1", "/data", "ext4", 200, 10), disk("nas:/x", "/nas", "nfs", 8000, 10),
		}, []string{"/data*", "/etc/hosts"}},
		"同一个设备名先后是两块盘": {[]NodeDisk{
			disk("/dev/sda2", "/", "ext4", 500, 100), disk("/dev/sdb1", "/media/a", "ext4", 1000, 100), disk("/dev/sdb1", "/media/b", "ext4", 2000, 100),
		}, []string{"/*", "/media/a", "/media/b"}},
		"没写设备名的不合": {[]NodeDisk{disk("", "/a", "ext4", 500, 100), disk("", "/b", "ext4", 500, 100)}, []string{"/a*", "/b"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			for range 2 { // 行的先后不影响怎么分、叫什么
				var got []string
				for _, v := range VolumesOf(c.disks) {
					mark := ""
					if v.System {
						mark = "*"
					} else if v.Boot {
						mark = "~"
					}
					got = append(got, v.Mount+mark)
				}
				if name != "没写设备名的不合" && !slices.Equal(got, c.want) || len(got) != len(c.want) {
					t.Errorf("得到 %v，应为 %v", got, c.want)
				}
				slices.Reverse(c.disks)
			}
		})
	}
}

// 别的挂载点看得到，名字用 / 或最短的
func TestVolumesOf_Mounts(t *testing.T) {
	v := VolumesOf([]NodeDisk{disk("/dev/sdb1", "/media/alice/DATA", "ext4", 8000, 1400), disk("/dev/sdb1", "/srv/hdd", "ext4", 8000, 1400), disk("/dev/sda1", "/", "ext4", 100, 50)})
	if len(v) != 2 || !slices.Equal(v[1].Mounts, []string{"/srv/hdd", "/media/alice/DATA"}) || v[1].Row != 1 || !v[1].Has("/media/alice/DATA") {
		t.Fatalf("得到 %+v", v)
	}
	if left := v[1].LeftPct(); left != 17.5 {
		t.Errorf("还剩 %v%%，应为 17.5", left)
	}
}

// ZFS：每个数据集报的是「自己用掉的 + 池里还剩的」，合成一块；单独定了上限的另列
func TestVolumesOf_ZFSPool(t *testing.T) {
	v := VolumesOf([]NodeDisk{
		disk("tank", "/tank", "zfs", 401, 400), disk("tank/media", "/tank/media", "zfs", 900, 400), disk("tank/backup", "/tank/backup", "zfs", 499, 400),
		disk("tank/media", "/export/media", "zfs", 900, 400), disk("tank/small", "/tank/small", "zfs", 100, 10), disk("/dev/sda1", "/", "ext4", 100, 50),
	})
	if len(v) != 3 || v[1].Mount != "/tank" || v[2].Mount != "/tank/small" {
		t.Fatalf("得到 %+v", v)
	}
	if pool := v[1]; pool.TotalBytes != (1+500+99+90+400)*gb || pool.AvailBytes != 400*gb || pool.UsagePct != 63.3 || !pool.Shared {
		t.Errorf("整个池：%+v", pool)
	}
	if v[2].TotalBytes != 100*gb || v[2].UsagePct != 90 {
		t.Errorf("定了上限的数据集：%+v", v[2])
	}
}

func TestNodeDisk_IOReadable(t *testing.T) {
	for want, list := range map[bool][]NodeDisk{
		true:  {{Device: "/dev/sda1"}, {Device: "nvme0n1"}, {Device: "/dev/md0"}, {Device: "/dev/root"}, {Device: "/dev/disk0", FSType: "apfs"}},
		false: {{Device: "/dev/mapper/vg-root"}, {Device: "tank/media", FSType: "zfs"}, {Device: "tank", FSType: "zfs"}, {Device: "/dev/root", IOUnknown: true}, {Device: "/dev/disk/by-uuid/0000"}, {}},
	} {
		for _, d := range list {
			if d.IOReadable() != want {
				t.Errorf("%+v：得到 %v", d, !want)
			}
		}
	}
}
