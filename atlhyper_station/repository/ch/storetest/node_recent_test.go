//go:build realstore

package storetest

import (
	"context"
	"slices"
	"testing"
	"time"

	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
)

// 三台只报「因为内存不够被终止的进程数」、一台只报温度的节点。都不报负载，别处按「最近有负载的」列节点时不会多出它们
const (
	killsSteady, killsRebooted, killsNew = "kills-steady", "kills-rebooted", "kills-new"
	warmNode                             = "warm-node"
	boardChip                            = "platform_board_0"
)

// sendNodeRecent 计数：一台一直开着（24 小时以前还有一次，不该算进去），一台中间重启过，一台刚接上二十分钟。
// 温度：temp1 有十分钟里的大半、最后一次冲高，temp2 只有四分钟，temp3 正好五分钟，temp4 两分多钟前就没有了
func sendNodeRecent(t *testing.T, now time.Time) {
	t.Helper()
	to := func(host string, list []object) {
		resource := resourceOf("node-numbers")
		resource["net.host.name"] = host
		send(t, "metrics", object{"resourceMetrics": []object{metricsOf(resource, list)}})
	}
	for host, readings := range map[string]map[time.Duration]float64{
		killsSteady:   {25 * time.Hour: 10, 23 * time.Hour: 16, 12 * time.Hour: 16, 6 * time.Hour: 18, time.Hour: 19},
		killsRebooted: {20 * time.Hour: 5, 10 * time.Hour: 7, 9 * time.Hour: 0, time.Hour: 9},
		killsNew:      {20 * time.Minute: 4, 5 * time.Minute: 5},
	} {
		var list []object
		for ago, value := range readings {
			list = append(list, gauge("node_vmstat_oom_kill", value, now.Add(-ago), nil))
		}
		to(host, list)
	}
	probe := func(sensor string) map[string]any { return map[string]any{"chip": boardChip, "sensor": sensor} }
	named := probe("temp1")
	named["label"] = "CPU Temperature"
	list := []object{gauge("node_hwmon_sensor_label", 1, now, named), gauge("node_hwmon_chip_names", 1, now, map[string]any{"chip": boardChip, "chip_name": "board_sensors"}),
		gauge("node_hwmon_temp_max_celsius", 74, now, probe("temp3")), gauge("node_hwmon_temp_crit_celsius", 80, now, probe("temp3"))}
	temperature := func(sensor string, ago time.Duration, value float64) {
		list = append(list, gauge("node_hwmon_temp_celsius", value, now.Add(-ago), probe(sensor)))
	}
	for i := 1; i <= 16; i++ {
		temperature("temp1", time.Duration(i)*30*time.Second, 80)
	}
	temperature("temp1", 0, 97)
	for i := range 4 {
		temperature("temp2", time.Duration(i)*time.Minute, 60)
	}
	for i := range 5 {
		temperature("temp3", time.Duration(i)*time.Minute, 50)
	}
	for i := 3; i <= 8; i++ {
		temperature("temp4", time.Duration(i)*time.Minute, 40)
	}
	to(warmNode, list)
}

// checkNodeRecent 最近 24 小时新增几个、从哪一刻算起，温度的平均与探头的名字：与送进去的对得上
func checkNodeRecent(t *testing.T, client sdk.ClickHouseClient) {
	t.Helper()
	now := time.Now().Truncate(time.Second)
	sendNodeRecent(t, now)
	read := func(host string) *metrics.NodeMetrics { // 每次换一个仓库：它一分钟才查一次计数
		nm, err := nodequery.NewMetricsQueryRepository(client, nodes()).GetNodeMetrics(context.Background(), host)
		if err != nil || slices.Contains(nm.Unavailable, metrics.SectionTemperature) {
			t.Fatalf("%s 没查成：%v，%+v", host, err, nm)
		}
		return nm
	}
	waitFor(t, "送进去的计数与温度一直没有到齐", time.Minute, func() bool {
		return read(killsNew).Memory.OOMKillsRecent != nil && len(read(warmNode).Temperature.Sensors) == 3
	})
	for host, want := range map[string]struct {
		count int64
		since time.Duration
	}{killsSteady: {3, 23 * time.Hour}, killsRebooted: {11, 20 * time.Hour}, killsNew: {1, 20 * time.Minute}} {
		if got := read(host).Memory.OOMKillsRecent; got == nil || got.Count != want.count || !got.From.Equal(now.Add(-want.since)) {
			t.Errorf("%s 最近新增：%+v，要 %d 个、从 %s 算起", host, got, want.count, now.Add(-want.since).UTC())
		}
	}
	if got := read(warmNode).Memory.OOMKillsRecent; got != nil {
		t.Errorf("没报过计数的应为不知道：%+v", got)
	}
	temperature := read(warmNode).Temperature
	if len(temperature.Sensors) != 3 {
		t.Fatalf("探头（早就没有读数的不算）：%+v", temperature.Sensors)
	}
	board, short, enough := temperature.Sensors[0], temperature.Sensors[1], temperature.Sensors[2]
	if board.Sensor != "temp1" || board.Label != "CPU Temperature" || board.ChipName != "board_sensors" || board.CurrentC != 97 || board.AvgC == nil || *board.AvgC != 81 || board.MaxC != 0 {
		t.Errorf("十分钟平均 81、现在 97：%+v", board)
	}
	if short.Sensor != "temp2" || short.Label != "" || short.CurrentC != 60 || short.AvgC != nil {
		t.Errorf("只有四分钟有采样的不给平均：%+v", short)
	}
	if enough.Sensor != "temp3" || enough.AvgC == nil || *enough.AvgC != 50 || enough.MaxC != 74 || enough.CritC != 80 {
		t.Errorf("五分钟有采样的给平均，自己标的线照给：%+v", enough)
	}
}
