package mac

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// facts 官方库没有给、要另外向系统要的
type facts interface {
	// Layout 现在的盘是怎么摆的
	Layout() (Layout, error)
	// NICs 各网卡连没连着、多快
	NICs() map[string]NIC
}

// AsLinux 读一次就换一次
func AsLinux(source prometheus.Gatherer) prometheus.Gatherer { return newGatherer(source, system{}) }

func newGatherer(source prometheus.Gatherer, from facts) *gatherer {
	return &gatherer{source: source, facts: from, disks: diskBook{ask: from.Layout}}
}

type gatherer struct {
	source prometheus.Gatherer
	facts  facts
	disks  diskBook
}

// Gather 有几项没有读成时，读成了的照样换
func (g *gatherer) Gather() ([]*dto.MetricFamily, error) {
	families, err := g.source.Gather()
	in := reading{}
	for _, family := range families {
		in[family.GetName()] = family
	}
	out := reading{}
	for _, name := range sameOnBoth {
		if family, ok := in[name]; ok {
			out[name] = family
		}
	}
	in.memory(out)
	in.disks(out, g.disks.layout(in.wholeDisks()))
	in.network(out, g.facts.NICs())
	in.thermal(out)
	in.system(out)
	return out.families(), err
}

// sameOnBoth 名字与意思都一样、原样送的
var sameOnBoth = []string{"node_cpu_seconds_total", "node_load1", "node_load5", "node_load15", "node_boot_time_seconds", "node_uname_info"}

// reading 一次读到的，按指标名放
type reading map[string]*dto.MetricFamily

func (r reading) families() []*dto.MetricFamily {
	names := make([]string, 0, len(r))
	for name := range r {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]*dto.MetricFamily, len(names))
	for i, name := range names {
		out[i] = r[name]
	}
	return out
}

// value 没有标签的那一种指标的值
func (r reading) value(name string) (float64, bool) {
	family, ok := r[name]
	if !ok || len(family.Metric) == 0 {
		return 0, false
	}
	return family.Metric[0].GetGauge().GetValue(), true
}

// gauge 加一条当前值；labels 是「名字, 值」一对一对的
func (r reading) gauge(name string, value float64, labels ...string) {
	family, ok := r[name]
	if !ok {
		family = &dto.MetricFamily{Name: new(name), Type: dto.MetricType_GAUGE.Enum()}
		r[name] = family
	}
	m := &dto.Metric{Gauge: &dto.Gauge{Value: &value}}
	for pair := range slices.Chunk(labels, 2) {
		m.Label = append(m.Label, &dto.LabelPair{Name: new(pair[0]), Value: new(pair[1])})
	}
	family.Metric = append(family.Metric, m)
}

func label(m *dto.Metric, name string) string {
	for _, l := range m.Label {
		if l.GetName() == name {
			return l.GetValue()
		}
	}
	return ""
}

// system 系统的名字：Linux 的在 pretty_name 里（/etc/os-release），库在 Mac 上只给分开的名字与版本
func (r reading) system(out reading) {
	family, ok := r["node_os_info"]
	if !ok || len(family.Metric) == 0 {
		return
	}
	name, version := label(family.Metric[0], "name"), label(family.Metric[0], "version")
	out.gauge("node_os_info", 1, "build_id", label(family.Metric[0], "build_id"), "id", "macos", "name", name, "pretty_name", name+" "+version, "version_id", version)
}
