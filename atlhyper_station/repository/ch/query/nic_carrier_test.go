package query

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
)

var nicT0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// nicAt 时间段起点之后第 sec 秒
func nicAt(sec int) time.Time { return nicT0.Add(time.Duration(sec) * time.Second) }

// samples 每 15 秒一次的计数 → 查询给出的「第一行 + 每次变化一行」（与 carrierChangesQuery 的 WHERE 同一个条件）
func samples(values ...float64) carrierSeries {
	s := carrierSeries{from: nicT0}
	for i, v := range values {
		at := nicAt(i * 15)
		if i > 0 && v != values[i-1] {
			s.changes = append(s.changes, carrierChange{prevAt: nicAt((i - 1) * 15), at: at, prev: int64(values[i-1]), value: int64(v)})
		}
		s.latest, s.lastAt = int64(v), at
	}
	return s
}

func dropsText(c *metrics.NetworkCarrier) string {
	if c == nil {
		return "不知道"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d 次", c.Drops)
	for _, d := range c.Recent {
		fmt.Fprintf(&b, " [%d-%d×%d]", int(d.After.Sub(nicT0).Seconds()), int(d.At.Sub(nicT0).Seconds()), d.Times)
	}
	if c.DownSince != nil {
		fmt.Fprintf(&b, " 从 %d 断着", int(c.DownSince.Sub(nicT0).Seconds()))
	}
	return b.String()
}

func TestCarrierOf_Drops(t *testing.T) {
	cases := []struct {
		name   string
		series carrierSeries
		up     bool
		boots  []time.Time
		want   string
	}{
		{"开机连上时的 1–2 不算，没变过就是 0 次", samples(2, 2, 2), true, nil, "0 次"},
		{"断开又连回加 2，算 1 次", samples(4, 4, 6, 6), true, nil, "1 次 [15-30×1]"},
		{"一次采样之间断了两次", samples(1, 5, 5), true, nil, "2 次 [0-15×2]"},
		{"断开与连回落在两次采样里，只算 1 次、时刻是断开那次", samples(2, 3, 3, 4), true, nil, "1 次 [0-15×1]"},
		{"断开后还没连回来", samples(2, 2, 3, 3), false, nil, "1 次 [15-30×1] 从 30 断着"},
		{"断过一次又断开还没连回来（加 3）", samples(2, 5), false, nil, "2 次 [0-15×2] 从 15 断着"},
		{"这一段之前就断着、这一段里连回来：不算断", samples(3, 3, 4, 4), true, nil, "0 次"},
		{"一直没连上的网卡", samples(1, 1, 1), false, nil, "0 次"},
		{"计数变小（驱动重载、重启）不算断线", samples(6, 6, 1, 1), true, nil, "0 次"},
		{"变小之后再断的照算", samples(6, 1, 3), true, nil, "1 次 [15-30×1]"},
		{"变小之前断的照算", samples(4, 6, 1), true, nil, "1 次 [0-15×1]"},
		{"变小之前那一段按它自己的单双认断开的时刻", samples(2, 3, 4, 1), true, nil, "1 次 [0-15×1]"},
		{"重启后的计数比重启前多 2：看着像断开又连回，按开机时刻认出是重启", samples(1, 1, 3, 3), true, []time.Time{nicAt(20)}, "0 次"},
		{"重启后计数反而更大：按开机时刻认出是重启，不算断线", samples(1, 1, 2, 2), true, []time.Time{nicAt(-86400), nicAt(20)}, "0 次"},
		{"重启后计数与重启前相同，之后又断", samples(2, 2, 2, 4), true, []time.Time{nicAt(20)}, "1 次 [30-45×1]"},
		{"开机时刻在这一段很早之前，不影响后面的断线", samples(2, 2, 4), true, []time.Time{nicAt(3)}, "1 次 [15-30×1]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := carrierOf(c.series, c.up, bootTimes{known: true, at: c.boots}, 24*time.Hour, c.series.lastAt)
			if dropsText(got) != c.want {
				t.Errorf("得到 %q，应为 %q", dropsText(got), c.want)
			}
			if got.WindowSeconds != 86400 || !got.From.Equal(nicT0) {
				t.Errorf("时间段与从哪时起有数：%+v", got)
			}
		})
	}
}

// 没有数据、数据停了、涨了但不知道是不是重启：都是不知道，⛔ 不给 0 次
func TestCarrierOf_Unknown(t *testing.T) {
	unknownBoots := bootTimes{}
	if got := carrierOf(samples(2, 4), true, unknownBoots, time.Hour, nicAt(15)); got != nil {
		t.Errorf("计数增加了但读不到开机时刻，分不清断线还是重启：%s", dropsText(got))
	}
	if got := carrierOf(samples(2, 2), true, unknownBoots, time.Hour, nicAt(15)); got == nil || got.Drops != 0 {
		t.Errorf("计数没增加，不需要开机时刻：%s", dropsText(got))
	}
	if got := carrierOf(samples(2, 2), true, bootTimes{known: true}, time.Hour, nicAt(15).Add(6*time.Minute)); got != nil {
		t.Errorf("最后一次采样在 6 分钟前，之后的不知道：%s", dropsText(got))
	}
	if got := carrierOf(carrierSeries{}, true, bootTimes{known: true}, time.Hour, nicT0); got != nil {
		t.Errorf("没有采样：%s", dropsText(got))
	}
}

// 断得再多，次数是全部的，记录只带最近的
func TestCarrierOf_KeepsRecentOnly(t *testing.T) {
	values := make([]float64, 0, 200)
	for i := range 101 {
		values = append(values, float64(2+2*i))
	}
	got := carrierOf(samples(values...), true, bootTimes{known: true}, 24*time.Hour, nicAt(100*15))
	if got.Drops != 100 || len(got.Recent) != metrics.MaxCarrierDrops || !got.LastDrop().At.Equal(nicAt(100*15)) {
		t.Errorf("次数 %d，记录 %d 条，最近一条 %v", got.Drops, len(got.Recent), got.LastDrop())
	}
}

func TestCarrierChangesQuery_Cheap(t *testing.T) {
	q := carrierChangesQuery(24 * time.Hour)
	for _, must := range []string{"FROM otel_metrics_sum", "MetricName = 'node_network_carrier_changes_total'", "INTERVAL 86400 SECOND", "PARTITION BY host, iface", "LIMIT ",
		"NOT match(Attributes['device']"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺 %q：\n%s", must, q)
		}
	}
	if n := strings.Count(q, "MetricName"); n != 1 {
		t.Errorf("只扫这一个指标：%d 处", n)
	}
}

// carrierClient 载波计数与开机时刻两条查询给备好的行，其余的不认
type carrierClient struct {
	sdk.ClickHouseClient
	db             *sql.DB
	changes, boots string // 代替它们在 SQLite 上执行的查询；空 = 查询失败
	asked          []string
}

func (c *carrierClient) Query(ctx context.Context, q string, _ ...any) (sdk.Rows, error) {
	standIn, name := c.boots, "boots"
	if strings.Contains(q, metricCarrierChanges) {
		standIn, name = c.changes, "changes"
	}
	c.asked = append(c.asked, name)
	if standIn == "" {
		return nil, sql.ErrConnDone
	}
	return c.db.QueryContext(ctx, standIn)
}

// carrierRows (主机, 网卡, 时刻, 计数, 上一次时刻, 上一次计数, 最后一次时刻)，时刻是相对现在的秒数
func carrierRows(now time.Time, rows ...[7]any) string {
	var sel []string
	for _, r := range rows {
		at := func(v any) int64 {
			if v == nil {
				return 0
			}
			return now.Unix() + int64(v.(int))
		}
		sel = append(sel, fmt.Sprintf("SELECT '%s', '%s', %d, %d.0, %d, %d.0, %d", r[0], r[1], at(r[2]), r[3], at(r[4]), r[5], at(r[6])))
	}
	return strings.Join(sel, " UNION ALL ")
}

func TestNICCarriers_PerNodeAndNIC(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	client := &carrierClient{db: querytest.SqliteDB(t),
		changes: carrierRows(now,
			[7]any{"node-1", "eno1", -86400, 4, nil, 4, -10}, [7]any{"node-1", "eno1", -3600, 6, -3615, 4, -10},
			[7]any{"node-1", "wlan0", -86400, 1, nil, 1, -10},
			[7]any{"node-2", "eth0", -600, 2, nil, 2, -10},
			[7]any{"node-2", "veth12", -86400, 2, nil, 2, -10}, [7]any{"node-2", "veth12", -60, 8, -75, 2, -10}),
		boots: fmt.Sprintf("SELECT 'node-1', %d UNION ALL SELECT 'node-2', %d", now.Unix()-900000, now.Unix()-900000)}
	r := &metricsRepository{client: client}

	nics := map[string]*metrics.NodeNetwork{"eno1": {Interface: "eno1", Up: true}, "wlan0": {Interface: "wlan0"}, "lo": {Interface: "lo", Up: true}}
	r.attachCarriers(context.Background(), "node-1", nics)
	if c := nics["eno1"].Carrier; c == nil || c.Drops != 1 || !c.LastDrop().At.Equal(now.Add(-time.Hour)) || !c.LastDrop().After.Equal(now.Add(-3615*time.Second)) {
		t.Errorf("主网卡断过一次：%+v", c)
	}
	if c := nics["wlan0"].Carrier; c == nil || c.Drops != 0 || c.DownSince != nil {
		t.Errorf("没用的网卡一直没连上，0 次：%+v", c)
	}
	if nics["lo"].Carrier != nil {
		t.Errorf("虚拟接口不给：%+v", nics["lo"].Carrier)
	}

	other := map[string]*metrics.NodeNetwork{"eth0": {Interface: "eth0", Up: true}, "veth12": {Interface: "veth12", Up: true}, "eth1": {Interface: "eth1", Up: true}}
	r.attachCarriers(context.Background(), "node-2", other)
	if c := other["eth0"].Carrier; c == nil || c.Drops != 0 || !c.From.Equal(now.Add(-10*time.Minute)) {
		t.Errorf("10 分钟前才有数据，写明从什么时候起：%+v", c)
	}
	if other["veth12"].Carrier != nil || other["eth1"].Carrier != nil {
		t.Errorf("虚拟接口不算、没有数据的不知道：%+v %+v", other["veth12"].Carrier, other["eth1"].Carrier)
	}
	if got := strings.Join(client.asked, ","); got != "changes,boots" {
		t.Errorf("一分钟之内所有节点共用一次查询：%s", got)
	}
}

// 都没断过时不读开机时刻；查询失败时都是不知道，一分钟之内不反复重试
func TestNICCarriers_QueryCost(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	quiet := &carrierClient{db: querytest.SqliteDB(t), changes: carrierRows(now, [7]any{"node-1", "eno1", -86400, 2, nil, 2, -10})}
	nics := map[string]*metrics.NodeNetwork{"eno1": {Interface: "eno1", Up: true}}
	(&metricsRepository{client: quiet}).attachCarriers(context.Background(), "node-1", nics)
	if c := nics["eno1"].Carrier; c == nil || c.Drops != 0 || len(quiet.asked) != 1 {
		t.Errorf("没有增加时一条查询就够：%+v %v", c, quiet.asked)
	}

	broken := &carrierClient{db: querytest.SqliteDB(t)}
	r := &metricsRepository{client: broken}
	for range 3 {
		nics["eno1"].Carrier = nil
		r.attachCarriers(context.Background(), "node-1", nics)
		if nics["eno1"].Carrier != nil {
			t.Errorf("查询失败是不知道：%+v", nics["eno1"].Carrier)
		}
	}
	if len(broken.asked) != 1 {
		t.Errorf("失败后一分钟之内不重试：%v", broken.asked)
	}

	// 开机时刻读不到：涨过的那块不知道，没涨的照给
	halfBroken := &carrierClient{db: querytest.SqliteDB(t), changes: carrierRows(now, [7]any{"node-1", "eno1", -86400, 2, nil, 2, -10}, [7]any{"node-1", "eno1", -60, 4, -75, 2, -10},
		[7]any{"node-1", "eno2", -86400, 2, nil, 2, -10})}
	two := map[string]*metrics.NodeNetwork{"eno1": {Interface: "eno1", Up: true}, "eno2": {Interface: "eno2", Up: true}}
	(&metricsRepository{client: halfBroken}).attachCarriers(context.Background(), "node-1", two)
	if two["eno1"].Carrier != nil || two["eno2"].Carrier == nil {
		t.Errorf("涨过的分不清是不是重启：%+v；没涨的是 0 次：%+v", two["eno1"].Carrier, two["eno2"].Carrier)
	}
}
