package query

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
)

// healthClient 两条查询各给备好的行；为空 = 那一条没有查成
type healthClient struct {
	sdk.ClickHouseClient
	db          *sql.DB
	disks, rest string
	asked       int
}

func (c *healthClient) Query(ctx context.Context, q string, _ ...any) (sdk.Rows, error) {
	c.asked++
	ready := c.disks
	if strings.Contains(q, metrics.MetricArrayDisks) {
		ready = c.rest
	}
	if ready == "" {
		return nil, sql.ErrConnDone
	}
	return c.db.QueryContext(ctx, ready)
}

func diskRow(host, name, device, state, attribute, unread, missing, value string) string {
	return "SELECT '" + strings.Join([]string{host, name, device, "EXAMPLE", "ssd", state, attribute, unread, missing}, "', '") + "', " + value
}

const nothing = "SELECT '', '', '', '', '', 0.0 WHERE 1 = 0"

// 没有给的留空，⛔ 不当成 0；没有送来过、停了、没有查到各是一种；几台共用一次查询
func TestHostHealth_SaysWhyItIsMissing(t *testing.T) {
	client := &healthClient{db: querytest.SqliteDB(t), rest: nothing, disks: strings.Join([]string{
		diskRow("node-1", metrics.MetricDiskHealthAt, "sda", "", "", "", "", "1800000000.0"),
		diskRow("node-1", metrics.MetricHardwareStatus, "sda", metrics.HardwarePredictedToFail, "", "", "", "1.0"),
		diskRow("node-1", metrics.MetricDiskSMART, "sda", "", metrics.SMARTMediaErrors, "", "", "2.0"),
		diskRow("node-2", metrics.MetricDiskReaderMissing, "", "", "", "", metrics.DiskReaderStopped, "1.0"),
		diskRow("node-2", metrics.MetricDiskSize, "sda", "", "", "", "", "5e11"),
		diskRow("node-3", metrics.MetricDiskReaderMissing, "", "", "", "", metrics.DiskReaderNotInstalled, "1.0"),
	}, " UNION ALL ")}
	r := &metricsRepository{client: client}
	of := func(host string) *metrics.HostHealth { return r.hostHealthOf(context.Background(), host) }
	one := of("node-1")
	if one.Reader != metrics.DiskReaderOK || len(one.Disks) != 1 || one.Memory != nil || one.RestUnread {
		t.Fatalf("%+v", one)
	}
	d := one.Disks[0]
	if d.State != metrics.HardwarePredictedToFail || *d.Uncorrectable != 2 || d.ReadAt.Unix() != 1800000000 || d.EnduranceUsed != nil || d.Pending != nil || d.Celsius != nil {
		t.Errorf("%+v", d)
	}
	if two := of("node-2"); two.Reader != metrics.DiskReaderStopped || len(two.Disks) != 1 {
		t.Errorf("停了的照样带上一次读到的：%+v", two)
	}
	if got := of("node-3").Reader; got != metrics.DiskReaderNotInstalled {
		t.Errorf("没有装：%q", got)
	}
	if got := of("node-4").Reader; got != metrics.DiskReaderSilent {
		t.Errorf("一条都没有：%q", got)
	}
	if client.asked != 2 {
		t.Errorf("几台共用一次：查了 %d 次", client.asked)
	}

	r = &metricsRepository{client: &healthClient{db: querytest.SqliteDB(t)}}
	if got := of("node-1"); got.Reader != metrics.DiskReaderNotSeen || !got.RestUnread {
		t.Errorf("没有查到不是没有打开：%+v", got)
	}
}
