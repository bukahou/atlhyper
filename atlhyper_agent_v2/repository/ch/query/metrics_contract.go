// metrics_contract.go 指标采集契约：Agent 查的 node_* 指标，采集器是否都采到了。

package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
)

// metricsCollectedWindow 是判定"已采集"的时间窗口。node-exporter 每 15s 一轮，
// 15 分钟内没有任何一行即视为未采集（留足 Collector 重启 / 网络抖动的余量）。
const metricsCollectedWindow = "15 MINUTE"

// VerifyMetricsCollected 核对 NodeExporterMetrics 清单里的每个指标近期在 ClickHouse 是否有数据。
//
// 缺失的指标意味着 Collector 的 keep regex 与 Agent 查询漂移 —— 查询会静默返回空，
// 页面上对应卡片空白且无任何报错。
//
// node-exporter 指标分布在 gauge 与 sum 两张表（counter 进 sum，瞬时值进 gauge），两张都查。
//
// due 各台节点上装了往这里送的 Agent、也该到了（见 NodeMetricsDue）：一次都没来过就不是「还没装」。
func VerifyMetricsCollected(ctx context.Context, client sdk.ClickHouseClient, due bool) {
	if client == nil {
		return
	}
	collected := make(map[string]struct{})
	for _, table := range []string{"otel_metrics_gauge", "otel_metrics_sum"} {
		names, err := recentMetricNames(ctx, client, table)
		if err != nil {
			logger.Warn("[契约自检] 指标采集核对查询失败", "table", table, "err", err)
			return // 一张表查不了就没法下结论，避免误报大批"未采集"
		}
		for _, n := range names {
			collected[n] = struct{}{}
		}
	}

	if len(collected) == 0 {
		ever, err := nodeMetricsEverCollected(ctx, client)
		if err != nil {
			logger.Warn("[契约自检] 查从前有没有节点指标失败", "table", "otel_metrics_gauge", "err", err)
			return
		}
		if !ever && due {
			logger.Warn("[契约自检] 各台节点上装了 Agent，却一次节点指标都没有收到，多半是它们送不到这里", "影响", "节点的读数、曲线与硬件一栏显示「暂无数据」",
				"处理", "看任意一台节点上 Agent 的 collector 日志：地址写错、集群里的名字解析不了、网络策略没放行收数据的端口（4318）")
			return
		}
		if !ever {
			logger.Info(nodeMetricsNever, "影响", "节点的读数、曲线与硬件一栏显示「暂无数据」")
			return
		}
	}

	missing, hardwareAbsent, optionalAbsent := missingMetrics(collected)
	for _, name := range optionalAbsent {
		logger.Info("[契约自检] 可以没有的指标没有采到", "指标", name, "没有时", optionalMetrics[name])
	}
	if len(hardwareAbsent) > 0 {
		logger.Info("[契约自检] 部分指标当前节点硬件不提供，对应卡片显示「无数据」",
			"指标", strings.Join(hardwareAbsent, ","))
	}
	if len(missing) > 0 {
		logger.Error("[契约漂移] Station 查询的 node-exporter 指标未被采集，对应卡片将空白",
			"缺失数", len(missing),
			"缺失", strings.Join(missing, ","),
			"处理", "看各台机器上抓 node-exporter 的采集器在不在；在的话它的配置是旧的，用这个版本的 render-collector-config 重新生成")
		return
	}
	logger.Info("[契约自检] 通过", "table", "otel_metrics", "column", "MetricName",
		"清单", len(NodeExporterMetrics), "缺失", 0)
}

// nodeMetricsDueAfter 起来之后多久还一次都没收到就不对了：Agent 一台一台换，每 15 秒抓一次，送不出去时攒着重发
const nodeMetricsDueAfter = 5 * time.Minute

// NodeMetricsDue 各台节点上的 Agent 该把节点指标送到了没有。since 是装了 Agent 的那种装法里 Station 起来的时刻，零值 = 没有装
func NodeMetricsDue(since, now time.Time) bool {
	return !since.IsZero() && now.Sub(since) >= nodeMetricsDueAfter
}

// nodeMetricsNever 一次都没来过不是漂移：采集节点的部件可以不装、可以晚装。来过之后又没了才是出了问题
const nodeMetricsNever = "[契约自检] 跳过：还没有收到过任何节点指标（没有装采集节点的部件，或它还没有送到）"

// nodeMetricsEverQuery 保留期里有没有过节点指标。按一个指标名查：表的排序键里有指标名，不用整表扫
const nodeMetricsEverQuery = "SELECT MetricName FROM otel_metrics_gauge WHERE MetricName = 'node_load1' AND " + ClusterNodesOnly + " LIMIT 1"

func nodeMetricsEverCollected(ctx context.Context, client sdk.ClickHouseClient) (bool, error) {
	rows, err := client.Query(ctx, nodeMetricsEverQuery)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	ever := rows.Next()
	return ever, rows.Err()
}

// recentMetricNames 取某表近期出现过的 node_* 指标名。
func recentMetricNames(ctx context.Context, client sdk.ClickHouseClient, table string) ([]string, error) {
	skips := newScanSkips("recentMetricNames")
	defer skips.report()
	// table 来自本文件白名单，非外部输入。
	q := fmt.Sprintf(
		"SELECT DISTINCT MetricName FROM %s WHERE MetricName LIKE 'node_%%' AND TimeUnix > now() - INTERVAL %s AND %s",
		table, metricsCollectedWindow, ClusterNodesOnly)
	rows, err := client.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			skips.add(err)
			continue
		}
		names = append(names, n)
	}
	return names, rows.Err()
}
