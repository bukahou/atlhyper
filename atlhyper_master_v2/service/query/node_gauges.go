package query

import (
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

// usualLookup 一项指标的基线；没有学过为 nil
type usualLookup func(metric string) *aiops.BaselineState

// nodeGauges 一台机器现在怎样；颜色沿用各读数已经判好的等级，⛔ 不另设阈值
func nodeGauges(v *model.NodeMetricsView, usual usualLookup) model.NodeGauges {
	b := gaugeBuilder{v: v, usual: usual, out: model.NodeGauges{Items: []model.NodeGauge{}, Absent: []model.NodeGaugeAbsent{}}}
	b.cpu()
	b.memory()
	b.disk()
	b.diskIO()
	b.network()
	b.temp()
	return b.out
}

type gaugeBuilder struct {
	v     *model.NodeMetricsView
	usual usualLookup
	out   model.NodeGauges
}

func (b *gaugeBuilder) add(g model.NodeGauge) {
	g.Value = round1(g.Value)
	b.out.Items = append(b.out.Items, g)
}

func (b *gaugeBuilder) absent(key model.NodeGaugeKey, reason model.GaugeAbsentReason) {
	b.out.Absent = append(b.out.Absent, model.NodeGaugeAbsent{Key: key, Reason: reason})
}

// has 这一类有没有数；没有的记下为什么
func (b *gaugeBuilder) has(key model.NodeGaugeKey, section string) bool {
	switch {
	case unavailableSections(&b.v.NodeMetrics)[section]:
		b.absent(key, model.GaugeAbsentUnavailable)
	case !b.v.HasRates(section) && key != model.GaugeDisk: // 用了多少不用两次采样
		b.absent(key, model.GaugeAbsentPending)
	default:
		return true
	}
	return false
}

func (b *gaugeBuilder) cpu() {
	if b.has(model.GaugeCPU, metrics.SectionCPU) {
		b.add(model.NodeGauge{Key: model.GaugeCPU, Value: b.v.CPU.UsagePct, Fill: share(b.v.CPU.UsagePct, 100), Tone: levelTone(b.v.Levels.CPU),
			Of: float64(b.v.CPU.Cores), Usual: b.against("cpu_usage", b.v.CPU.UsagePct)})
	}
}

func (b *gaugeBuilder) memory() {
	if b.has(model.GaugeMemory, metrics.SectionMemory) {
		m := b.v.Memory
		b.add(model.NodeGauge{Key: model.GaugeMemory, Value: m.UsagePct, Fill: share(m.UsagePct, 100), Tone: levelTone(b.v.Levels.Memory),
			Of: float64(m.TotalBytes), Free: m.AvailableBytes, Usual: b.against("memory_usage", m.UsagePct)})
	}
}

func (b *gaugeBuilder) disk() {
	if !b.has(model.GaugeDisk, metrics.SectionDisks) {
		return
	}
	i := fullestDisk(b.v)
	if i < 0 {
		b.absent(model.GaugeDisk, model.GaugeAbsentUnavailable)
		return
	}
	d := b.v.Disks[i]
	g := model.NodeGauge{Key: model.GaugeDisk, Value: d.UsagePct, Fill: share(d.UsagePct, 100), Tone: levelTone(b.v.Levels.Disks[i].Usage), Of: float64(d.TotalBytes), Free: d.AvailBytes, Mount: d.MountPoint}
	if p := b.v.PrimaryDiskIndex; p != nil && *p == i { // 学过的只有主磁盘
		g.Usual = b.against("disk_usage", d.UsagePct)
	}
	b.add(g)
}

func (b *gaugeBuilder) diskIO() {
	if !b.has(model.GaugeDiskIO, metrics.SectionDisks) {
		return
	}
	p := b.v.PrimaryDiskIndex
	if p == nil || *p >= len(b.v.Disks) {
		b.absent(model.GaugeDiskIO, model.GaugeAbsentUnavailable)
		return
	}
	d := &b.v.Disks[*p]
	if why := model.DiskIOUnavailableOf(d); why != "" {
		b.absent(model.GaugeDiskIO, why)
		return
	}
	b.add(model.NodeGauge{Key: model.GaugeDiskIO, Value: d.ReadBytesPerSec + d.WriteBytesPerSec, Fill: share(d.IOUtilPct, 100), Tone: levelTone(b.v.Levels.Disks[*p].IOUtil)})
}

func (b *gaugeBuilder) network() {
	if !b.has(model.GaugeNetwork, metrics.SectionNetworks) {
		return
	}
	rx, tx := b.v.ActiveBytesPerSec()
	g := model.NodeGauge{Key: model.GaugeNetwork, Value: rx + tx, Tone: b.v.NIC.Tone}
	busiest := 0.0 // 收与发各走各的，看忙的那一头
	for i := range b.v.Networks {
		if n := &b.v.Networks[i]; n.Active() && metrics.PhysicalNIC(n.Interface) && n.SpeedBps > 0 {
			g.Of += float64(n.SpeedBps)
			busiest += max(n.RxBytesPerSec, n.TxBytesPerSec)
		}
	}
	if g.Of > 0 {
		g.Fill = share(busiest, g.Of)
	}
	b.add(g)
}

func (b *gaugeBuilder) temp() {
	if !b.has(model.GaugeTemp, metrics.SectionTemperature) {
		return
	}
	c := buildHardwareRow(&b.v.NodeMetrics).CPUTemp
	if c == nil {
		b.absent(model.GaugeTemp, model.GaugeAbsentUnavailable)
		return
	}
	g := model.NodeGauge{Key: model.GaugeTemp, Value: c.Value, Tone: levelTone(c.Status), Of: c.Crit}
	if c.Crit > 0 {
		g.Fill = share(c.Value, c.Crit)
	}
	b.add(g)
}

// against 与平时比；没有学过为 nil
func (b *gaugeBuilder) against(metric string, value float64) *model.NodeUsual {
	if b.usual == nil {
		return nil
	}
	st := b.usual(metric)
	if st == nil {
		return nil
	}
	r := aiops.UsualRangeOf(st)
	out := &model.NodeUsual{Against: model.UsualSame, Value: round1(r.EMA), Delta: hwRound(value-r.EMA, 1), Samples: r.Samples, LearnAfter: aiops.ColdStartMinCount}
	switch {
	case r.Learning:
		out.Against = model.UsualLearning
	case value > r.High:
		out.Against = model.UsualHigher
	case value < r.Low:
		out.Against = model.UsualLower
	}
	return out
}

// fullestDisk 用得最满的分区在 disks 里的下标，没有为 -1。启动分区（/boot 下面的）只有几百 MB、用掉多少平时没有意义，要注意了才算
func fullestDisk(v *model.NodeMetricsView) int {
	at := -1
	for i := range v.Disks {
		d := &v.Disks[i]
		boot := d.MountPoint == "/boot" || strings.HasPrefix(d.MountPoint, "/boot/")
		if d.MountPoint == "" || i >= len(v.Levels.Disks) || boot && !worse(v.Levels.Disks[i].Usage) {
			continue
		}
		if at < 0 || d.UsagePct > v.Disks[at].UsagePct {
			at = i
		}
	}
	return at
}

func levelTone(s model.HardwareStatus) model.Tone {
	switch s {
	case model.HardwareWarn, model.HardwareCrit:
		return model.Tone(s)
	case model.HardwareGood:
		return model.ToneOK
	}
	return model.ToneUnknown
}

// share 占几成，不超过 100
func share(part, whole float64) *float64 {
	v := round1(min(max(part/whole*100, 0), 100))
	return &v
}
