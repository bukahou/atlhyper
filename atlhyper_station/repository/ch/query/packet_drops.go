// packet_drops.go 各节点的网络层丢了多少包、为什么，和平时比。

package query

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/metrics"
)

// 计数器只在真丢过之后才有序列，所以「没有序列」分不清是没丢还是没抓到：另看抓取自带的 up（每台每次抓取都有一行）。
// 平时多少见 packet_drops_usual.go。

const (
	// dropWindow 「最近」多长；dropLookback 多读一次采样（60 秒一次），这一段才数得满
	dropWindow   = 10 * time.Minute
	dropLookback = dropWindow + time.Minute
	// dropStaleAfter 最后一次抓到早于这么久：不知道现在丢没丢
	dropStaleAfter = 5 * time.Minute
	// dropTTL 查一次用多久；没有采集时隔 dropAbsentTTL 再看有没有开始采
	dropTTL       = time.Minute
	dropAbsentTTL = 5 * time.Minute

	// maxDropRows 一次最多读多少条序列
	maxDropRows = 20000
)

// dropSeriesKey 一条序列（来源以后带上别的标签时，先按序列算增量再相加）
const dropSeriesKey = sqlpart.RuntimeSeriesKey

type packetDropRepository struct {
	client sdk.ClickHouseClient

	mu       sync.Mutex
	latest   *metrics.PacketDrops
	latestAt time.Time
	usual    usualBook
	usualDue time.Time
}

// NewPacketDropRepository 创建丢包查询仓库
func NewPacketDropRepository(client sdk.ClickHouseClient) repository.PacketDropRepository {
	return newPacketDropRepository(client)
}

func newPacketDropRepository(client sdk.ClickHouseClient) *packetDropRepository {
	return &packetDropRepository{client: client}
}

// RecentPacketDrops 见 repository.PacketDropRepository
func (r *packetDropRepository) RecentPacketDrops(ctx context.Context) (*metrics.PacketDrops, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.latest != nil {
		ttl := dropTTL
		if len(r.latest.Nodes) == 0 {
			ttl = dropAbsentTTL
		}
		if now.Sub(r.latestAt) < ttl {
			return r.latest, nil
		}
	}
	series, err := r.queryRecent(ctx)
	if err != nil {
		return nil, fmt.Errorf("查最近的丢包: %w", err)
	}
	scraped, err := r.queryScraped(ctx)
	if err != nil {
		return nil, fmt.Errorf("查丢包计数抓没抓到: %w", err)
	}
	if len(series)+len(scraped) > 0 && !now.Before(r.usualDue) {
		r.usualDue = now.Add(usualTTL)
		if usual, err := r.queryUsual(ctx); err != nil {
			r.usualDue = now.Add(usualRetry)
			logger.Warn("平时丢多少包查询失败，先用上一次算的", "err", err)
		} else {
			r.usual = usual
		}
	}
	next := assembleDrops(series, scraped, r.usual, now)
	logDropNodes(r.latest, next)
	r.latest, r.latestAt = next, now
	return next, nil
}

// logDropNodes 抓得到几台变了就记一行：上线时、哪台抓不到了时看得出来；一直没有采集的集群只在启动时记一次
func logDropNodes(prev, next *metrics.PacketDrops) {
	count := func(d *metrics.PacketDrops) (known int) {
		for _, n := range d.Nodes {
			if n.Known {
				known++
			}
		}
		return known
	}
	if prev != nil && len(prev.Nodes) == len(next.Nodes) && count(prev) == count(next) {
		return
	}
	if len(next.Nodes) == 0 {
		logger.Info("[丢包计数] 没有采集（网络插件不是 Cilium、或采集器没抓时正常）")
		return
	}
	logger.Info("[丢包计数] 抓得到的节点", "抓得到", count(next), "共", len(next.Nodes))
}

// dropSample 一条序列最近这一段
type dropSample struct {
	node, reason, protocol string
	delta, first           float64 // 涨了几个、第一次采样的值
	firstAt, lastAt        int64
}

// scrapeSpan 一台节点这一段里第一次、最后一次抓到的时刻；一次都没抓到为 0
type scrapeSpan struct{ first, last int64 }

func recentDropsQuery() string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS node, Attributes['reason'] AS reason, Attributes['protocol'] AS protocol,
		       %s AS delta, argMin(Value, TimeUnix) AS first_value,
		       toInt64(toUnixTimestamp(min(TimeUnix))) AS first_at, toInt64(toUnixTimestamp(max(TimeUnix))) AS last_at
		FROM otel_metrics_sum
		WHERE MetricName = '%s' AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY node, reason, protocol, %s
		LIMIT %d`, metricnames.PacketDropNode, sqlpart.GaugeCounterDelta, metricnames.MetricPacketDrops, int64(dropLookback/time.Second), dropSeriesKey, maxDropRows)
}

func (r *packetDropRepository) queryRecent(ctx context.Context) ([]dropSample, error) {
	rows, err := r.client.Query(ctx, recentDropsQuery())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dropSample
	for rows.Next() {
		var s dropSample
		if err := rows.Scan(&s.node, &s.reason, &s.protocol, &s.delta, &s.first, &s.firstAt, &s.lastAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// scrapedNodesQuery up 是抓取自带的：1 抓到了，0 没抓到
func scrapedNodesQuery() string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS node,
		       toInt64(toUnixTimestamp(minIf(TimeUnix, Value = 1))) AS first_at, toInt64(toUnixTimestamp(maxIf(TimeUnix, Value = 1))) AS last_at
		FROM otel_metrics_gauge
		WHERE ServiceName = '%s' AND MetricName = 'up' AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY node
		LIMIT %d`, metricnames.PacketDropNode, metricnames.PacketDropJob, int64(dropLookback/time.Second), maxDropRows)
}

func (r *packetDropRepository) queryScraped(ctx context.Context) (map[string]scrapeSpan, error) {
	rows, err := r.client.Query(ctx, scrapedNodesQuery())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]scrapeSpan{}
	for rows.Next() {
		var node string
		var s scrapeSpan
		if err := rows.Scan(&node, &s.first, &s.last); err != nil {
			return nil, err
		}
		out[node] = s
	}
	return out, rows.Err()
}

func dropReasonOf(raw string) string {
	if unified, ok := metricnames.PacketDropReasons[raw]; ok {
		return unified
	}
	return raw
}

// assembleDrops 按节点、原因合起来；抓到过、没丢过的节点也列（没有一种原因）
func assembleDrops(series []dropSample, scraped map[string]scrapeSpan, usual usualBook, now time.Time) *metrics.PacketDrops {
	type tally struct {
		total      float64
		byProtocol map[string]float64
		byRaw      map[string]float64 // 来源自己的写法 → 个数（悬停里给人看）
	}
	fresh := func(at int64) bool { return at > 0 && now.Sub(time.Unix(at, 0)) <= dropStaleAfter }
	known, reasons := map[string]bool{}, map[string]map[string]*tally{}
	for node, span := range scraped {
		known[node] = fresh(span.last)
	}
	for _, s := range series {
		known[s.node] = known[s.node] || fresh(s.lastAt)
		n := s.delta
		if first := scraped[s.node].first; first > 0 && s.firstAt > first+1 {
			n += s.first // 之前抓到过这台、没有这条序列：是这一段里才开始丢的
		}
		if n <= 0 {
			continue
		}
		reason := dropReasonOf(s.reason)
		if reasons[s.node] == nil {
			reasons[s.node] = map[string]*tally{}
		}
		t := reasons[s.node][reason]
		if t == nil {
			t = &tally{byProtocol: map[string]float64{}, byRaw: map[string]float64{}}
			reasons[s.node][reason] = t
		}
		t.total += n
		t.byProtocol[s.protocol] += n
		t.byRaw[s.reason] += n
	}
	out := &metrics.PacketDrops{CheckedAt: now.UTC(), WindowSeconds: int64(dropWindow / time.Second), Nodes: make([]metrics.NodeDrops, 0, len(known))}
	for node, ok := range known {
		nd := metrics.NodeDrops{Node: node, Known: ok, UsualWindows: usual.windows[node], Reasons: []metrics.DropReason{}}
		for reason, t := range reasons[node] {
			if !ok {
				break
			}
			nd.Reasons = append(nd.Reasons, metrics.DropReason{Reason: reason, Raw: byCount(t.byRaw), Protocols: byCount(t.byProtocol), Count: int64(t.total + 0.5), Usual: usual.drops[nodeReason{node, reason}]})
		}
		slices.SortFunc(nd.Reasons, func(a, b metrics.DropReason) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Reason, b.Reason))
		})
		out.Nodes = append(out.Nodes, nd)
	}
	slices.SortFunc(out.Nodes, func(a, b metrics.NodeDrops) int { return cmp.Compare(a.Node, b.Node) })
	return out
}

// byCount 多的在前
func byCount(counts map[string]float64) []string {
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b)) })
	return names
}
