package insight

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

// 哪块盘要注意就说哪一块：数据盘说还剩多少、几天满，系统盘照旧说用了多少，两块都有事时都说
func TestDiskPhrases(t *testing.T) {
	const gib = int64(1) << 30
	disk := func(device, mount string, totalGB, availGB int64) metrics.NodeDisk {
		return metrics.NodeDisk{Device: device, MountPoint: mount, FSType: "ext4", TotalBytes: totalGB * gib, AvailBytes: availGB * gib, UsagePct: round1(100 - float64(availGB)/float64(totalGB)*100)}
	}
	node := func(days *float64, disks ...metrics.NodeDisk) *model.NodeMetricsView {
		primary := 0
		v := &model.NodeMetricsView{NodeMetrics: metrics.NodeMetrics{NodeName: "node-1", Disks: disks}, PrimaryDiskIndex: &primary, Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.NodeStatusDisk}}
		v.Volumes = model.NodeVolumesOf(&v.NodeMetrics, func(v *metrics.DiskVolume) model.DiskOutlook { return model.DiskOutlook{Days: days} })
		v.Levels.Disks = make([]model.NodeDiskLevels, len(disks))
		for i := range v.Volumes {
			v.Levels.Disks[v.Volumes[i].Volume.Row].Usage = v.Volumes[i].Level
		}
		if i := model.VolumeToName(v.Volumes); i >= 0 {
			v.NamedVolume = &i
		}
		return v
	}
	days := 12.34
	for name, c := range map[string]struct {
		node *model.NodeMetricsView
		want string
	}{
		"系统盘":        {node(nil, disk("/dev/sda1", "/", 100, 15)), `[{"code":"node.disk","params":{"pct":85}}]`},
		"数据盘几天后满":    {node(&days, disk("/dev/sda1", "/", 100, 50), disk("/dev/sdb1", "/data", 1000, 400)), `[{"code":"node.data_disk_days","params":{"days":12.3,"leftBytes":429496729600,"mount":"/data"}}]`},
		"数据盘只剩这么多":   {node(nil, disk("/dev/sda1", "/", 100, 50), disk("/dev/sdb1", "/data", 1000, 30)), `[{"code":"node.data_disk_left","params":{"leftBytes":32212254720,"leftPct":3,"mount":"/data"}}]`},
		"放系统东西的分区":   {node(nil, disk("/dev/sda1", "/", 100, 50), disk("/dev/sdb1", "/var", 100, 5)), `[{"code":"node.other_disk","params":{"mount":"/var","pct":95}}]`},
		"系统盘与数据盘都有事": {node(nil, disk("/dev/sda1", "/", 100, 15), disk("/dev/sdb1", "/data", 1000, 30)), `[{"code":"node.disk","params":{"pct":85}},{"code":"node.data_disk_left","params":{"leftBytes":32212254720,"leftPct":3,"mount":"/data"}}]`},
	} {
		if got := asJSON(t, diskPhrases(c.node)); got != c.want {
			t.Errorf("%s：%s", name, got)
		}
		if got := nodeInsight(c.node, nil, nil, time.Now()); asJSON(t, got.Headline) != asJSON(t, diskPhrases(c.node)[0]) || got.Tone != model.ToneWarn {
			t.Errorf("%s：第一句说的不是这块盘：%+v", name, got)
		}
	}
}
