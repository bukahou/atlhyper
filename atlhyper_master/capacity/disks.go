// disks.go 一台机器的各块盘：每天的最大值归到哪一块、存成哪一项、照现在的速度哪天满。

package capacity

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// isDisk 说的是一块盘
func isDisk(kind string) bool {
	return kind == model.CapacityKindNodeDisk || kind == model.CapacityKindMachineDisk || isDataDisk(kind)
}

func isDataDisk(kind string) bool {
	return kind == model.CapacityKindNodeDataDisk || kind == model.CapacityKindMachineDataDisk
}

// diskKind 节点与机器、系统盘与数据盘各是一种：满线、告警线与说法都不同
func diskKind(outside, system bool) string {
	switch {
	case outside && system:
		return model.CapacityKindMachineDisk
	case outside:
		return model.CapacityKindMachineDataDisk
	case system:
		return model.CapacityKindNodeDisk
	}
	return model.CapacityKindNodeDataDisk
}

// fullLine 用到多少算满：节点系统盘按参数（kubelet 默认的驱逐线），其余种类按 100%
func fullLine(kind string, p model.CapacityParams) float64 {
	if kind == model.CapacityKindNodeDisk && p.DiskFullPct > 0 {
		return p.DiskFullPct
	}
	return 100
}

// alertLine 图上的告警线：数据盘是还剩百分之几，其余种类按参数
func alertLine(kind string, p model.CapacityParams) float64 {
	if isDataDisk(kind) {
		return 100 - model.DataDiskWarnLeftPct
	}
	return p.AlertPct
}

// dataDiskTone 与节点页、检测同一个判断；没有事为空
func dataDiskTone(item model.CapacityForecast) string {
	if tone := model.ToneOfLevel(model.DataDiskLevel(100-item.NowPct, item.Eta.Days)); tone != model.ToneOK {
		return string(tone)
	}
	return ""
}

// diskKey 主磁盘一台只有一项，键里没有挂载点；别的带挂载点。known 是已经存着的：同一块盘换了名字
// （多挂了一处更短的）时接着用原来的键，攒下的历史不断
func diskKey(known []model.CapacityForecast, kind, host string, v *metrics.DiskVolume) string {
	key := kind + ":" + host
	if v.Primary {
		return key
	}
	for _, it := range known {
		if it.Kind == kind && it.Subject.Name == host && it.Key != key && v.Has(it.Mount) {
			return it.Key
		}
	}
	return key + ":" + v.Mount
}

// diskDays 一块盘每天已用比例的最大值，按日期排
type diskDays struct {
	volume metrics.DiskVolume
	points []model.CapacityPoint
}

// daysByVolume 一台机器各挂载点每天的最大值归到各块盘。哪几个挂载点是同一块盘看各自最近一天的样子
func daysByVolume(rows []metrics.NodeDiskDay) []diskDays {
	latest := map[string]metrics.NodeDiskDay{}
	for _, d := range rows {
		if cur, ok := latest[d.Mount]; !ok || d.Day > cur.Day || d.Day == cur.Day && d.TotalBytes > cur.TotalBytes {
			latest[d.Mount] = d
		}
	}
	mounts := make([]string, 0, len(latest))
	for mount := range latest {
		mounts = append(mounts, mount)
	}
	slices.Sort(mounts)
	disks := make([]metrics.NodeDisk, 0, len(mounts))
	for _, mount := range mounts {
		d := latest[mount]
		disks = append(disks, dayRow(d))
	}
	out := []diskDays{}
	for _, v := range metrics.VolumesOf(disks) {
		if v.Boot {
			continue
		}
		byDay := map[string][]metrics.NodeDisk{}
		for _, d := range rows {
			if v.Has(d.Mount) {
				byDay[d.Day] = append(byDay[d.Day], dayRow(d))
			}
		}
		one := diskDays{volume: v}
		for day, list := range byDay {
			one.points = append(one.points, model.CapacityPoint{Day: day, Value: round1(usedThatDay(&v, list))})
		}
		slices.SortFunc(one.points, func(a, b model.CapacityPoint) int { return strings.Compare(a.Day, b.Day) })
		out = append(out, one)
	}
	return out
}

func dayRow(d metrics.NodeDiskDay) metrics.NodeDisk {
	return metrics.NodeDisk{MountPoint: d.Mount, Device: d.Device, FSType: d.FSType, TotalBytes: d.TotalBytes, UsagePct: d.MaxPct,
		AvailBytes: d.TotalBytes - int64(d.MaxPct/100*float64(d.TotalBytes))}
}

// usedThatDay 挂在几处的是同一个数，取最大；一个池里的几个数据集合起来算
func usedThatDay(v *metrics.DiskVolume, list []metrics.NodeDisk) float64 {
	pct := 0.0
	if v.Shared {
		for _, whole := range metrics.VolumesOf(list) {
			pct = max(pct, whole.UsagePct)
		}
		return pct
	}
	for i := range list {
		pct = max(pct, list[i].UsagePct)
	}
	return pct
}

// collectDisks 各台机器各块盘的每天最大值 → 各自一项；known 是这个集群已经存着的
func collectDisks(fresh map[string]freshEntry, days []metrics.NodeDiskDay, known []model.CapacityForecast) {
	byHost := map[string][]metrics.NodeDiskDay{}
	for _, d := range days {
		if d.Node != "" && d.Mount != "" && d.TotalBytes > 0 {
			byHost[d.Node] = append(byHost[d.Node], d)
		}
	}
	for host, rows := range byHost {
		name, outside := machine.NameOfHost(host)
		if !outside {
			name = host
		}
		for _, d := range daysByVolume(rows) {
			v, kind := &d.volume, diskKind(outside, d.volume.System)
			key := diskKey(known, kind, name, v)
			fresh[key] = freshEntry{points: d.points, item: model.CapacityForecast{Key: key, Kind: kind, Subject: model.CapacitySubject{Name: name},
				Mount: v.Mount, CapacityBytes: v.TotalBytes, UsedBytes: v.TotalBytes - v.AvailBytes}}
		}
	}
}

// volumeOfItem 这一项说的盘现在的样子；没有快照、磁盘没采到、盘不在了为 nil。here 是这台机器这一轮看得到自己的盘
func volumeOfItem(snap *cluster.ClusterSnapshot, item model.CapacityForecast) (v *metrics.DiskVolume, here bool) {
	if snap == nil || snap.OTel == nil {
		return nil, false
	}
	hosts := snap.OTel.MetricsNodes
	if item.Kind == model.CapacityKindMachineDisk || item.Kind == model.CapacityKindMachineDataDisk {
		hosts = snap.OTel.Machines
	}
	for i := range hosts {
		nm := &hosts[i]
		if nm.NodeName != item.Subject.Name || slices.Contains(nm.Unavailable, metrics.SectionDisks) || len(nm.Disks) == 0 {
			continue
		}
		for _, one := range nm.Volumes() {
			if one.Has(item.Mount) {
				return &one, true
			}
		}
		return nil, true
	}
	return nil, false
}

func liveOfVolume(v *metrics.DiskVolume) *liveReading {
	return &liveReading{pct: v.UsagePct, usedBytes: v.TotalBytes - v.AvailBytes, capacityBytes: v.TotalBytes}
}

// diskBook 各集群存着的各块盘的预测：节点页、检测每一轮都要问，不每次读库。改写与删除都经 Service 的 save、drop，两边一致
type diskBook struct {
	mu   sync.Mutex
	rows map[string]map[string]model.CapacityForecastDetail // 集群 → 键
}

// of 一个集群的；第一次问时从库里读，读不出来时这一次当作没有、下一次再读
func (b *diskBook) of(ctx context.Context, s *Service, clusterID string) map[string]model.CapacityForecastDetail {
	b.mu.Lock()
	defer b.mu.Unlock()
	if rows, ok := b.rows[clusterID]; ok {
		return rows
	}
	stored, err := s.repo.List(ctx, clusterID, kindForecast)
	if err != nil {
		log.Warn("读各块盘的预测失败", "cluster", clusterID, "err", err)
		return nil
	}
	rows := map[string]model.CapacityForecastDetail{}
	for _, r := range stored {
		var d model.CapacityForecastDetail
		if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
			log.Warn("库里的预测解析失败，这一项当作没有", "cluster", clusterID, "key", r.Key, "err", err)
			continue
		}
		if isDisk(d.Item.Kind) {
			rows[r.Key] = d
		}
	}
	if b.rows == nil {
		b.rows = map[string]map[string]model.CapacityForecastDetail{}
	}
	b.rows[clusterID] = rows
	return rows
}

// set 改写一项；detail 为 nil 是删掉。换一份新的，读的人手里的那份不动
func (b *diskBook) set(clusterID, key string, detail *model.CapacityForecastDetail) {
	b.mu.Lock()
	defer b.mu.Unlock()
	old, loaded := b.rows[clusterID]
	if !loaded {
		return // 还没有人问过：问的时候从库里读到的就是新的
	}
	rows := make(map[string]model.CapacityForecastDetail, len(old)+1)
	for k, d := range old {
		rows[k] = d
	}
	if delete(rows, key); detail != nil && isDisk(detail.Item.Kind) {
		rows[key] = *detail
	}
	b.rows[clusterID] = rows
}

// DiskOutlook 一块盘照现在的速度大约哪天满：与容量页同一项预测、同一个算法，现在用了多少按 v
func (s *Service) DiskOutlook(clusterID, host string, v *metrics.DiskVolume) model.DiskOutlook {
	out := model.DiskOutlook{State: model.CapacityEtaInsufficient}
	stored := s.disks.of(s.ctx, s, clusterID)
	for _, key := range slices.Sorted(maps.Keys(stored)) { // 对得上的不止一项时，每次都取同一项
		d := stored[key]
		if d.Item.Subject.Name != host || !sameDisk(&d.Item, host, v) {
			continue
		}
		now := forecastOf(d.Item, d.History, s.today(), s.cfg.Params, liveOfVolume(v))
		return model.DiskOutlook{State: model.DiskOutlookState(now.Item.Eta.State), Days: now.Item.Eta.Days, FullAt: now.FullAt}
	}
	return out
}

func sameDisk(it *model.CapacityForecast, host string, v *metrics.DiskVolume) bool {
	if primary := it.Key == it.Kind+":"+host; primary || v.Primary {
		return primary && v.Primary
	}
	return v.Has(it.Mount)
}

// climbsAndDrops 这块盘涨上去、自己清掉，来回过不止一次，现在还没有超过清掉之前的最高处：轮流删旧备份、旧日志的盘都这样，
// 照这几天的涨速算会一直说快满了
func climbsAndDrops(history []model.CapacityPoint, tr trend, now float64) bool {
	last, drops := "", 0
	for _, j := range tr.jumps {
		if j.DeltaPct < 0 {
			drops++
			if !j.Live {
				last = j.Day
			}
		}
	}
	if drops < 2 {
		return false
	}
	peak := 0.0
	for _, p := range history {
		if last == "" || p.Day < last {
			peak = max(peak, p.Value)
		}
	}
	return now <= peak
}
