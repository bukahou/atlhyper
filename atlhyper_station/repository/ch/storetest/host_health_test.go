//go:build realstore

package storetest

import (
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

// healthSamples 一块固态盘（先说自己快坏了，最近一批又说好的）、一块接在 USB 上的、一块最近一批里已经没有的；
// 软 RAID 少一块、正在重建，ZFS 的池，两个内存控制器的纠错
func healthSamples(at time.Time, i int) (out []object) {
	array, pool := map[string]any{"device": "md0"}, map[string]any{"zpool": "tank"}
	with := func(base map[string]any, key, value string) map[string]any {
		out := map[string]any{key: value}
		for k, v := range base {
			out[k] = v
		}
		return out
	}
	out = append(out, gauge(metrics.MetricArrayDisksRequired, 2, at, array), gauge(metrics.MetricArrayDisks, 1, at, with(array, "state", "active")),
		gauge(metrics.MetricArrayDisks, 0, at, with(array, "state", "failed")), gauge(metrics.MetricArrayDisks, 1, at, with(array, "state", "spare")),
		gauge(metrics.MetricArrayState, 0, at, with(array, "state", metrics.ArrayActive)), gauge(metrics.MetricArrayState, 1, at, with(array, "state", metrics.ArrayRecovering)),
		gauge(metrics.MetricArrayBlocks, 1000, at, array), gauge(metrics.MetricArrayBlocksSynced, 125, at, array),
		gauge(metrics.MetricPoolState, 1, at, with(pool, "state", metrics.PoolOnline)), gauge(metrics.MetricPoolState, 0, at, with(pool, "state", metrics.PoolDegraded)),
		sum(metrics.MetricMemoryCorrected, 3, at, map[string]any{"controller": "0"}), sum(metrics.MetricMemoryCorrected, 4, at, map[string]any{"controller": "1"}),
		sum(metrics.MetricMemoryUncorrected, 0, at, map[string]any{"controller": "0"}))
	if i != 4 && i != 12 { // 盘的十分钟才送一批：这里送两批，中间那一段什么都没有
		return out
	}
	disk := func(device, model, kind string) map[string]any {
		return map[string]any{metrics.AttrHardwareID: device, metrics.AttrHardwareModel: model, metrics.AttrDiskType: kind}
	}
	ssd, state := disk("sda", "EXAMPLE SSD 480G", "ssd"), metrics.HardwareOK
	if i == 4 {
		state = metrics.HardwarePredictedToFail
		out = append(out, gauge(metrics.MetricDiskSize, 4e12, at, disk("sdc", "EXAMPLE HDD 4T", "hdd")))
	}
	usb := disk("sdb", "EXAMPLE USB", "hdd")
	return append(out, gauge(metrics.MetricDiskSize, 480e9, at, ssd), gauge(metrics.MetricDiskHealthAt, float64(diskReadAt.Unix()), at, ssd),
		gauge(metrics.MetricHardwareStatus, 1, at, with(ssd, metrics.AttrHardwareState, state)), gauge(metrics.MetricDiskEndurance, 0.77, at, with(ssd, metrics.AttrDiskState, metrics.DiskRemaining)),
		gauge(metrics.MetricDiskWritten, 91e12, at, ssd), gauge(metrics.MetricDiskTemperature, 41, at, ssd),
		gauge(metrics.MetricDiskSMART, float64(5-i/12), at, with(ssd, metrics.AttrSMARTAttribute, metrics.SMARTPending)),
		gauge(metrics.MetricDiskSize, 1e12, at, usb), gauge(metrics.MetricDiskHealthNone, 1, at, with(usb, metrics.AttrDiskUnread, "usb")))
}

var diskReadAt = time.Unix(1_800_000_000, 0).UTC()

func checkHealth(t *testing.T, h *metrics.HostHealth) {
	t.Helper()
	if h == nil || h.Reader != metrics.DiskReaderOK || h.RestUnread {
		t.Fatalf("盘的健康：%+v", h)
	}
	if len(h.Disks) != 2 {
		t.Fatalf("只看最近那一批里的盘：%+v", h.Disks)
	}
	ssd, usb := h.Disks[0], h.Disks[1]
	if ssd.Device != "sda" || ssd.Model != "EXAMPLE SSD 480G" || ssd.Kind != "ssd" || ssd.SizeBytes != 480e9 || ssd.State != metrics.HardwareOK || !ssd.ReadAt.Equal(diskReadAt) ||
		*ssd.EnduranceUsed != 0.23 || *ssd.WrittenBytes != 91e12 || *ssd.Celsius != 41 || *ssd.Pending != 4 || ssd.Reallocated != nil || ssd.SpareLeft != nil {
		t.Errorf("固态盘：%+v", ssd)
	}
	if usb.Device != "sdb" || usb.Unread != "usb" || usb.ReadAt != nil || usb.State != "" || usb.Pending != nil {
		t.Errorf("读不到的：%+v", usb)
	}
	if len(h.Arrays) != 1 || h.Arrays[0].State != metrics.ArrayRecovering || h.Arrays[0].Active != 1 || h.Arrays[0].Required != 2 || h.Arrays[0].Spare != 1 || *h.Arrays[0].SyncedPct != 12.5 {
		t.Errorf("软 RAID：%+v", h.Arrays)
	}
	if len(h.Pools) != 1 || h.Pools[0] != (metrics.StoragePool{Name: "tank", State: metrics.PoolOnline}) {
		t.Errorf("ZFS：%+v", h.Pools)
	}
	if h.Memory == nil || h.Memory.Corrected != 7 || h.Memory.Uncorrected != 0 {
		t.Errorf("内存纠错：%+v", h.Memory)
	}
}
