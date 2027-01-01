package query

import (
	"testing"

	"AtlHyper/model_v3/metrics"
)

// /dev/root 的几行归到真的那块盘上，读写才对得上；认不出的标成取不到，⛔ 不留着 0 当真的
func TestPlaceRootAlias(t *testing.T) {
	rows := func(disks ...*metrics.NodeDisk) map[string][]*metrics.NodeDisk {
		out := map[string][]*metrics.NodeDisk{}
		for _, d := range disks {
			dev := normalizeBlockDevice(d.Device)
			out[dev] = append(out[dev], d)
		}
		return out
	}
	root, efi, temp := &metrics.NodeDisk{Device: "/dev/root", MountPoint: "/"}, &metrics.NodeDisk{Device: "/dev/sda15", MountPoint: "/boot/efi"}, &metrics.NodeDisk{Device: "/dev/sdb1", MountPoint: "/mnt"}
	known := rows(root, efi, temp)
	placeRootAlias(known, []string{"sda", "sdb"})
	if len(known["sda"]) != 2 || known["root"] != nil || root.IOUnknown {
		t.Errorf("归到 sda 上：%v %+v", known, root)
	}
	unknown := rows(root, temp)
	placeRootAlias(unknown, []string{"sda", "sdb"})
	if len(unknown["root"]) != 1 || !root.IOUnknown || temp.IOUnknown {
		t.Errorf("认不出是哪块：%+v", root)
	}
	root.IOUnknown = false
	if placeRootAlias(rows(root), nil); root.IOUnknown {
		t.Error("读写还没有两次采样，不能说成认不出")
	}
}
