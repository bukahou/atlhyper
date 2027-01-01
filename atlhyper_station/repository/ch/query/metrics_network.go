// metrics_network.go 节点的网卡：状态、收发、错误与丢包。

package query

import (
	"context"

	"AtlHyper/model_v3/metrics"
)

// fillNetworks 填充网络指标；rated = 收发算得出来（要两次采样）
func (r *metricsRepository) fillNetworks(ctx context.Context, ip string, nm *metrics.NodeMetrics) (rated bool, err error) {
	skips := newScanSkips("fillNetworks")
	defer skips.report()
	// 网络状态 (gauge)
	query := `
		SELECT Attributes['device'] AS iface,
		       argMaxIf(Value, TimeUnix, MetricName='node_network_up') AS up,
		       argMaxIf(Value, TimeUnix, MetricName='node_network_speed_bytes') AS speed,
		       argMaxIf(Value, TimeUnix, MetricName='node_network_mtu_bytes') AS mtu
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_network_up', 'node_network_speed_bytes', 'node_network_mtu_bytes')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY iface
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return rated, err
	}
	defer rows.Close()

	ifMap := make(map[string]*metrics.NodeNetwork)
	for rows.Next() {
		var n metrics.NodeNetwork
		var up, speed, mtu float64
		if err := rows.Scan(&n.Interface, &up, &speed, &mtu); err != nil {
			skips.add(err)
			continue
		}
		n.Up = up > 0
		n.SpeedBps = int64(speed)
		n.MTU = int(mtu)
		ifMap[n.Interface] = &n
	}

	// 网络吞吐 (rate from sum)
	rateQuery := `
		SELECT Attributes['device'] AS iface, MetricName, ` + CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName IN (
			'node_network_receive_bytes_total', 'node_network_transmit_bytes_total',
			'node_network_receive_packets_total', 'node_network_transmit_packets_total',
			'node_network_receive_errs_total', 'node_network_transmit_errs_total',
			'node_network_receive_drop_total', 'node_network_transmit_drop_total'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY iface, MetricName
		HAVING ` + TwoSamples + `
	`
	rateRows, err := r.client.Query(ctx, rateQuery, ip)
	if err != nil {
		return rated, err
	}
	defer rateRows.Close()

	for rateRows.Next() {
		var iface, metricName string
		var rate float64
		if err := rateRows.Scan(&iface, &metricName, &rate); err != nil {
			continue
		}
		rated = true
		n, ok := ifMap[iface]
		if !ok {
			n = &metrics.NodeNetwork{Interface: iface}
			ifMap[iface] = n
		}
		switch metricName {
		case "node_network_receive_bytes_total":
			n.RxBytesPerSec = roundTo(rate, 2)
		case "node_network_transmit_bytes_total":
			n.TxBytesPerSec = roundTo(rate, 2)
		case "node_network_receive_packets_total":
			n.RxPktPerSec = roundTo(rate, 2)
		case "node_network_transmit_packets_total":
			n.TxPktPerSec = roundTo(rate, 2)
		case "node_network_receive_errs_total":
			n.RxErrPerSec = roundTo(rate, 2)
		case "node_network_transmit_errs_total":
			n.TxErrPerSec = roundTo(rate, 2)
		case "node_network_receive_drop_total":
			n.RxDropPerSec = roundTo(rate, 2)
		case "node_network_transmit_drop_total":
			n.TxDropPerSec = roundTo(rate, 2)
		}
	}

	r.attachCarriers(ctx, ip, ifMap)
	for _, n := range ifMap {
		nm.Networks = append(nm.Networks, *n)
	}
	return rated, nil
}
