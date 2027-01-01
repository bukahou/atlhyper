package query

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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
		b.add(model.NodeGauge{Key: model.GaugeCPU, Value: b.v.CPU.UsagePct, Fill: share(b.v.CPU.UsagePct, 100), Tone: model.ToneOfLevel(b.v.Levels.CPU),
			Of: float64(b.v.CPU.Cores), Usual: b.against("cpu_usage", b.v.CPU.UsagePct)})
	}
}

func (b *gaugeBuilder) memory() {
	if b.has(model.GaugeMemory, metrics.SectionMemory) {
		m := b.v.Memory
		b.add(model.NodeGauge{Key: model.GaugeMemory, Value: m.UsagePct, Fill: share(m.UsagePct, 100), Tone: model.ToneOfLevel(b.v.Levels.Memory),
			Of: float64(m.TotalBytes), Free: m.AvailableBytes, Usual: b.against("memory_usage", m.UsagePct)})
	}
}

func (b *gaugeBuilder) disk() {
	if !b.has(model.GaugeDisk, metrics.SectionDisks) {
		return
	}
	d := primaryVolume(b.v)
	if d == nil {
		b.absent(model.GaugeDisk, model.GaugeAbsentUnavailable)
		return
	}
	b.add(model.NodeGauge{Key: model.GaugeDisk, Value: d.UsagePct, Fill: share(d.UsagePct, 100), Tone: d.Tone, Of: float64(d.TotalBytes), Free: d.AvailBytes, Mount: d.Mount,
		Usual: b.against("disk_usage", d.UsagePct)})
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
	g := model.NodeGauge{Key: model.GaugeDiskIO, Value: d.ReadBytesPerSec + d.WriteBytesPerSec, Tone: model.ToneOfLevel(b.v.Levels.Disks[*p].IOUtil)}
	if b.v.OnLinux() { // 别的系统不说盘忙着多久
		g.Fill = share(d.IOUtilPct, 100)
	}
	b.add(g)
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
	g := model.NodeGauge{Key: model.GaugeTemp, Value: c.Value, Tone: model.ToneOfLevel(c.Status), Of: c.Crit}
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

// primaryVolume 系统盘（主磁盘所在的那块）；没有为 nil
func primaryVolume(v *model.NodeMetricsView) *model.NodeVolume {
	for i := range v.Volumes {
		if v.Volumes[i].Primary {
			return &v.Volumes[i]
		}
	}
	return nil
}

// share 占几成，不超过 100
func share(part, whole float64) *float64 {
	v := round1(min(max(part/whole*100, 0), 100))
	return &v
}
