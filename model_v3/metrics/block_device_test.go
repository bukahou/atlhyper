package metrics

import "testing"

// 只写着 /dev/root 的根分区：一块盘的就是它；几块的看 /boot 在哪一块；认不出的不猜
func TestRootBlockDevice(t *testing.T) {
	root := NodeDisk{Device: "/dev/root", MountPoint: "/"}
	efi := NodeDisk{Device: "/dev/sda15", MountPoint: "/boot/efi"}
	temp := NodeDisk{Device: "/dev/sdb1", MountPoint: "/mnt"}
	for name, c := range map[string]struct {
		disks []NodeDisk
		whole []string
		want  string
	}{
		"只有一块":           {[]NodeDisk{root}, []string{"nvme0n1"}, "nvme0n1"},
		"回环、光驱、卷不算":      {[]NodeDisk{root}, []string{"loop0", "sr0", "dm-0", "zram0", "vda"}, "vda"},
		"两块，启动分区说得清":     {[]NodeDisk{root, temp, efi}, []string{"sda", "sdb"}, "sda"},
		"两块，没有启动分区":      {[]NodeDisk{root, temp}, []string{"sda", "sdb"}, ""},
		"启动分区所在的盘没有读写计数": {[]NodeDisk{root, efi}, []string{"sdb", "sdc"}, ""},
		"一块真的盘的计数都没有":    {[]NodeDisk{root}, []string{"loop0"}, ""},
	} {
		if got := RootBlockDevice(c.disks, c.whole); got != c.want {
			t.Errorf("%s：%q，要 %q", name, got, c.want)
		}
	}
	if !root.RootAlias() || efi.RootAlias() {
		t.Error("认错了 /dev/root")
	}
}

// 更长的历史按盘画：存储卷映射出来的编号会换，叠在别的盘上的一层底下那块另有一行，都不当成这台机器自己的盘
func TestOwnDisk(t *testing.T) {
	for dev, want := range map[string]bool{
		"sda": true, "nvme0n1": true, "vda": true, "mmcblk0": true, "md0": true, "disk0": true,
		"rbd0": false, "rbd12": false, "nbd3": false, "drbd1": false, "dm-0": false, "": false,
		"sr0": false, "fd0": false, "loop7": false, "ram0": false, "zram0": false,
	} {
		if got := OwnDisk(dev); got != want {
			t.Errorf("OwnDisk(%q) = %v", dev, got)
		}
	}
}

func TestPodVolumeMount(t *testing.T) {
	for path, want := range map[string]bool{
		"/": false, "/var/lib/kubelet": false, "/data": false, "/srv/kubelet/pods": false,
		"/var/lib/kubelet/pods/0000-1/volumes/kubernetes.io~csi/pvc-1/mount": true,
		"/var/lib/k0s/kubelet/pods/0000-2/volume-subpaths/config/app/0":      true,
	} {
		if got := PodVolumeMount(path); got != want {
			t.Errorf("PodVolumeMount(%q) = %v", path, got)
		}
	}
}
