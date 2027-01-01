// metrics_network.go 节点的网卡：状态、收发、错误与丢包。

package query

import (
	"context"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/metrics"
)

// fillNetworks 填充网络指标；rated = 收发算得出来（要两次采样）
func (r *metricsRepository) fillNetworks(ctx context.Context, ip string, nm *metrics.NodeMetrics) (rated bool, err error) {
	skips := sqlpart.NewScanSkips("fillNetworks")
	defer skips.Report()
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
			skips.Add(err)
			continue
		}
		n.Up = up > 0
		n.SpeedBps = int64(speed)
		n.MTU = int(mtu)
		ifMap[n.Interface] = &n
	}

	// 网络吞吐 (rate from sum)
	rateQuery := `
		SELECT Attributes['device'] AS iface, MetricName, ` + sqlpart.CounterRateExpr + ` AS rate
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
		HAVING ` + sqlpart.TwoSamples + `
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
			n.RxBytesPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_transmit_bytes_total":
			n.TxBytesPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_receive_packets_total":
			n.RxPktPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_transmit_packets_total":
			n.TxPktPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_receive_errs_total":
			n.RxErrPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_transmit_errs_total":
			n.TxErrPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_receive_drop_total":
			n.RxDropPerSec = sqlpart.RoundTo(rate, 2)
		case "node_network_transmit_drop_total":
			n.TxDropPerSec = sqlpart.RoundTo(rate, 2)
		}
	}

	r.attachCarriers(ctx, ip, ifMap)
	for _, n := range ifMap {
		nm.Networks = append(nm.Networks, *n)
	}
	return rated, nil
}
