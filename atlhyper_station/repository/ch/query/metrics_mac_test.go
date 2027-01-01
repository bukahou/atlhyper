package query

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/machine"
	"AtlHyper/model/machine/macreading"
)

// macStore 库里只有那台 Mac 报过的：照查询里点名的指标、要的几列给行。查到了它有的、却不认得要哪几列时报错
type macStore struct {
	t       *testing.T
	samples []macreading.Sample
}

// asked 查询里点了名的
func (m macStore) asked(q string) (out []macreading.Sample) {
	for _, s := range m.samples {
		if strings.Contains(q, "'"+s.Name+"'") {
			out = append(out, s)
		}
	}
	return out
}

// pivot 按标签归成一行一行，后面是各个指标的值；没有的是 0，与 argMaxIf 一样
func pivot(asked []macreading.Sample, labels, names []string) [][]any {
	byKey := map[string][]any{}
	for _, s := range asked {
		var key string
		row := make([]any, 0, len(labels)+len(names))
		for _, l := range labels {
			key += s.Labels[l] + "\x00"
			row = append(row, s.Labels[l])
		}
		if byKey[key] == nil {
			for range names {
				row = append(row, 0.0)
			}
			byKey[key] = row
		}
		if i := slices.Index(names, s.Name); i >= 0 {
			byKey[key][len(labels)+i] = s.Value
		}
	}
	return slices.Collect(maps.Values(byKey))
}

func (m macStore) Query(_ context.Context, q string, args ...any) (sdk.Rows, error) {
	if len(args) > 0 && args[0] != machine.HostID(macreading.Name) {
		return nil, fmt.Errorf("查的是 %v", args[0])
	}
	asked := m.asked(q)
	each := func(row func(s macreading.Sample) []any) (sdk.Rows, error) {
		out := &querytest.RowSet{}
		for _, s := range asked {
			out.Rows = append(out.Rows, row(s))
		}
		return out, nil
	}
	switch {
	case strings.Contains(q, "SELECT DISTINCT ResourceAttributes['net.host.name']"):
		return &querytest.RowSet{Rows: [][]any{{machine.HostID(macreading.Name)}}}, nil
	case strings.Contains(q, "Attributes['pretty_name']"):
		return each(func(s macreading.Sample) []any {
			return []any{machine.HostID(macreading.Name), s.Labels["pretty_name"]}
		})
	case strings.Contains(q, "Attributes['mode'] AS mode"):
		return each(func(s macreading.Sample) []any { return []any{s.Labels["mode"], s.PerSecond} })
	case strings.Contains(q, "AS v, count() AS n"):
		return each(func(s macreading.Sample) []any { return []any{s.Name, s.Value, uint64(1)} })
	case strings.Contains(q, "SELECT MetricName, argMax(Value, TimeUnix)\n"):
		return each(func(s macreading.Sample) []any { return []any{s.Name, s.Value} })
	case strings.Contains(q, "Attributes['mountpoint'] AS mp"):
		return &querytest.RowSet{Rows: pivot(asked, []string{"device", "mountpoint", "fstype"}, []string{"node_filesystem_size_bytes", "node_filesystem_avail_bytes", "node_filesystem_files", "node_filesystem_files_free", "node_filesystem_readonly"})}, nil
	case strings.Contains(q, "MetricName='node_network_up') AS up"):
		return &querytest.RowSet{Rows: pivot(asked, []string{"device"}, []string{"node_network_up", "node_network_speed_bytes", "node_network_mtu_bytes"})}, nil
	case strings.Contains(q, "Attributes['device'] AS device, MetricName, "+sqlpart.CounterRateExpr), strings.Contains(q, "Attributes['device'] AS iface, MetricName, "+sqlpart.CounterRateExpr):
		return each(func(s macreading.Sample) []any { return []any{s.Labels["device"], s.Name, s.PerSecond} })
	case len(asked) > 0:
		m.t.Errorf("它有 %s，这条查询却不认得：%s", asked[0].Name, q)
	}
	return &querytest.RowSet{}, nil
}

func (m macStore) QueryRow(_ context.Context, q string, _ ...any) sdk.Row {
	asked := m.asked(q)
	row := &querytest.RowSet{At: 1}
	switch {
	case len(asked) == 0:
		m.t.Errorf("它没有：%s", q)
	case strings.Contains(q, "count(DISTINCT Attributes['cpu'])"):
		cores := map[string]bool{}
		for _, s := range asked {
			cores[s.Labels["cpu"]] = true
		}
		row.Rows = [][]any{{len(cores)}}
	case strings.Contains(q, "Attributes['release'], Attributes['machine']"):
		row.Rows = [][]any{{asked[0].Labels["release"], asked[0].Labels["machine"]}}
	default:
		m.t.Errorf("不认得：%s", q)
	}
	return row
}

func (macStore) Ping(context.Context) error { return nil }
func (macStore) Close() error               { return nil }

// 真的 Mac 报过的一次，Station 填出来是什么样：每一样都进了该在的地方，它没有的（压力、换页、温度、风扇、校时）不多出来。
// 同一份 station.json，真的 ClickHouse 上也比一遍（storetest），主控的页面从它接着走
func TestListMachineMetrics_RealMac(t *testing.T) {
	samples, err := macreading.Samples()
	if err != nil {
		t.Fatal(err)
	}
	slices.SortStableFunc(samples, func(a, b macreading.Sample) int { return -cmp.Compare(a.Name, b.Name) }) // 库里给的先后不一定
	list, err := (&metricsRepository{client: macStore{t: t, samples: samples}}).ListMachineMetrics(context.Background())
	if err != nil || len(list) != 1 || list[0].NodeName != macreading.Name {
		t.Fatalf("%+v %v", list, err)
	}
	if err := macreading.CheckStation(list[0]); err != nil {
		t.Error(err)
	}
}
