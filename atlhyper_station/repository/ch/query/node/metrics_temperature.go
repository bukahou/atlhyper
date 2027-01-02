// metrics_temperature.go 节点的温度：各传感器的当前值与阈值，CPU 温度的历史。

package node

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/metrics"
)

// 判温度高不高用的平均：看最近 tempAvgMinutes 分钟，里面至少有 tempAvgMinMinutes 分钟有采样才算数
// （少于一半时，几十秒的冲高就能把平均抬过线）。按「有采样的分钟」数，不按采样个数：各处的采集间隔不一样
const (
	tempAvgMinutes    = 10
	tempAvgMinMinutes = 5
)

// fillTemperature 填充温度指标：所有 hwmon 传感器 + 可读 chip 名 + 探头自己标的名字。
// CPU 温度 / 阈值取 CPU 类传感器（coretemp / SoC thermal zone）里最热的一个，
// 不再取 Sensors[0]（那取决于 ClickHouse 的返回顺序，NVMe 排前面就会把盘温当 CPU 温）。
func (r *metricsRepository) fillTemperature(ctx context.Context, ip string, nm *metrics.NodeMetrics, chipNameByPath map[string]string) error {
	skips := sqlpart.NewScanSkips("fillTemperature")
	defer skips.Report()
	query := fmt.Sprintf(`
		SELECT Attributes['chip'] AS chip, Attributes['sensor'] AS sensor,
		       anyIf(Attributes['label'], MetricName='node_hwmon_sensor_label') AS label,
		       argMaxIf(Value, TimeUnix, MetricName='node_hwmon_temp_celsius') AS current,
		       argMaxIf(Value, TimeUnix, MetricName='node_hwmon_temp_max_celsius') AS maxv,
		       argMaxIf(Value, TimeUnix, MetricName='node_hwmon_temp_crit_celsius') AS crit,
		       avgIf(Value, MetricName='node_hwmon_temp_celsius') AS mean,
		       uniqExactIf(toStartOfMinute(TimeUnix), MetricName='node_hwmon_temp_celsius') AS minutes
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_hwmon_temp_celsius', 'node_hwmon_temp_max_celsius', 'node_hwmon_temp_crit_celsius', 'node_hwmon_sensor_label')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d MINUTE
		GROUP BY chip, sensor
		HAVING countIf(MetricName='node_hwmon_temp_celsius' AND TimeUnix >= now() - INTERVAL 2 MINUTE) > 0
		ORDER BY chip, sensor
	`, tempAvgMinutes)
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	var hottestCPU *metrics.TempSensor
	for rows.Next() {
		var s metrics.TempSensor
		var mean float64
		var minutes uint64
		if err := rows.Scan(&s.Chip, &s.Sensor, &s.Label, &s.CurrentC, &s.MaxC, &s.CritC, &mean, &minutes); err != nil {
			skips.Add(err)
			continue
		}
		s.Label = strings.TrimSpace(s.Label)
		if minutes >= tempAvgMinMinutes {
			s.AvgC = new(sqlpart.RoundTo(mean, 2))
		}
		s.ChipName = chipNameByPath[s.Chip]
		s.CurrentC = sqlpart.RoundTo(s.CurrentC, 2)
		s.MaxC = sanitizeTempLimit(s.MaxC)
		s.CritC = sanitizeTempLimit(s.CritC)
		nm.Temperature.Sensors = append(nm.Temperature.Sensors, s)
		if s.Class() == metrics.TempClassCPU && (hottestCPU == nil || s.CurrentC > hottestCPU.CurrentC) {
			last := nm.Temperature.Sensors[len(nm.Temperature.Sensors)-1]
			hottestCPU = &last
		}
	}
	if hottestCPU != nil {
		nm.Temperature.CPUTempC = sqlpart.RoundTo(hottestCPU.CurrentC, 1)
		nm.Temperature.CPUMaxC = hottestCPU.MaxC
		nm.Temperature.CPUCritC = hottestCPU.CritC
	}
	return nil
}

// queryChipNames 取 hwmon chip 路径 → 可读名（node_hwmon_chip_names 的 chip / chip_name 标签）。
// 查不到返回空 map，调用方按「无可读名」降级，不报错。
func (r *metricsRepository) queryChipNames(ctx context.Context, ip string) map[string]string {
	names := make(map[string]string)
	rows, err := r.client.Query(ctx, `
		SELECT DISTINCT Attributes['chip'], Attributes['chip_name']
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_chip_names'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
	`, ip)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var chip, name string
		if err := rows.Scan(&chip, &name); err == nil && chip != "" {
			names[chip] = name
		}
	}
	return names
}

// tempLimitCeilingC 超过它的温度阈值视为传感器垃圾值（实测 NVMe temp2 上报 max=65261.85）
const tempLimitCeilingC = 200

// sanitizeTempLimit 把物理上不可能的阈值归零，交给 Master 按画像兜底
func sanitizeTempLimit(v float64) float64 {
	if v <= 0 || v > tempLimitCeilingC {
		return 0
	}
	return v
}

// queryTempSeries CPU 温度历史：每格的平均与每格里的最高值（同一条查询）
func (r *metricsRepository) queryTempSeries(ctx context.Context, span nodeSpan) (avg, peak []metrics.Point, err error) {
	skips := sqlpart.NewScanSkips("queryTempSeries")
	defer skips.Report()
	// 按 chip 分开取每格的平均值（与其余曲线一样按格平均：CPU 温度几秒内就能冲高十几度，按格取最大值会比节点表的读数一直高一截），
	// 在这里按 CPU 类筛（chip 的可读名来自 node_hwmon_chip_names）、取最热的一个：
	// 与节点表、快照的 CPUTempC 同一个口径，不把主板、硬盘等传感器算成 CPU 温度；
	// 同时取每格里的最高值（短时冲高在平均里会被抹平，另画一条）
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       Attributes['chip'] AS chip,
		       avg(Value) AS temp_c,
		       max(Value) AS temp_max
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_temp_celsius'
		  AND `+inNodeSpan+`
		GROUP BY ts, chip
		ORDER BY ts, chip
	`, span.stepSec())

	rows, err := r.client.Query(ctx, query, span.args()...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var temps []tempRow
	for rows.Next() {
		var row tempRow
		if err := rows.Scan(&row.ts, &row.chip, &row.value, &row.peak); err != nil {
			skips.Add(err)
			continue
		}
		temps = append(temps, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	avg, peak = cpuTempSeries(temps, r.queryChipNames(ctx, span.host))
	return avg, peak, nil
}

// tempRow 温度曲线一格里一个 chip 的平均值与最高值
type tempRow struct {
	ts    time.Time
	chip  string
	value float64
	peak  float64
}

// cpuTempSeries 每格取 CPU 类传感器（metrics.TempSensor.Class，与 fillTemperature 的 CPUTempC 同一个分类）里最热的一个：
// 平均取各传感器平均里最高的，最高取各传感器最高值里最高的；没有 CPU 类传感器的格不出点。rows 须按时间排好
func cpuTempSeries(rows []tempRow, chipNames map[string]string) (avg, peak []metrics.Point) {
	avg, peak = []metrics.Point{}, []metrics.Point{}
	for _, row := range rows {
		s := metrics.TempSensor{Chip: row.chip, ChipName: chipNames[row.chip]}
		if s.Class() != metrics.TempClassCPU {
			continue
		}
		v, p := sqlpart.RoundTo(row.value, 1), sqlpart.RoundTo(row.peak, 1)
		if n := len(avg); n > 0 && avg[n-1].Timestamp.Equal(row.ts) {
			avg[n-1].Value = max(avg[n-1].Value, v)
			peak[n-1].Value = max(peak[n-1].Value, p)
			continue
		}
		avg = append(avg, metrics.Point{Timestamp: row.ts, Value: v})
		peak = append(peak, metrics.Point{Timestamp: row.ts, Value: p})
	}
	return avg, peak
}
