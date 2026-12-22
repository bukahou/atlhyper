// metrics_hardware.go 节点的风扇与散热设备。

package query

import (
	"context"

	"AtlHyper/model_v3/metrics"
)

// fillHardware 填充风扇 / 散热设备 / 欠压告警。
// 任一传感器不存在时对应切片为空 / 指针为 nil，Master 据此显示「无数据」。
func (r *metricsRepository) fillHardware(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	hw := &metrics.NodeHardware{Fans: []metrics.FanSensor{}, Cooling: []metrics.CoolingDevice{}}

	fanRows, err := r.client.Query(ctx, `
		SELECT Attributes['chip'], Attributes['sensor'], argMax(Value, TimeUnix)
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_fan_rpm'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY Attributes['chip'], Attributes['sensor']
	`, ip)
	if err == nil {
		for fanRows.Next() {
			var f metrics.FanSensor
			if err := fanRows.Scan(&f.Chip, &f.Sensor, &f.RPM); err == nil {
				hw.Fans = append(hw.Fans, f)
			}
		}
		fanRows.Close()
	}

	coolRows, err := r.client.Query(ctx, `
		SELECT Attributes['name'] AS name, Attributes['type'] AS type,
		       argMaxIf(Value, TimeUnix, MetricName='node_cooling_device_cur_state') AS cur,
		       argMaxIf(Value, TimeUnix, MetricName='node_cooling_device_max_state') AS maxv
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_cooling_device_cur_state', 'node_cooling_device_max_state')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY name, type
		ORDER BY type, name
	`, ip)
	if err == nil {
		for coolRows.Next() {
			var c metrics.CoolingDevice
			var cur, maxv float64
			if err := coolRows.Scan(&c.Name, &c.Type, &cur, &maxv); err == nil {
				c.CurState, c.MaxState = int(cur), int(maxv)
				hw.Cooling = append(hw.Cooling, c)
			}
		}
		coolRows.Close()
	}

	nm.Hardware = hw
	return nil
}
