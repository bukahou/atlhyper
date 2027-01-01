package changes

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

const (
	// nicDropHold 同一块网卡一条记录最多合多长一段；刚记过的网卡又断时攒满这么久再记一条，反复断开不把时间线刷满
	nicDropHold = 10 * time.Minute
	// nicDropLookback 主控启动后往回读多久的记录，认出快照里哪些断开已经记过（快照只带最近 24 小时的）
	nicDropLookback = 26 * time.Hour
	maxNICDropRows  = 2000
)

// nicDropDetail 一条「节点的网卡断开过」的详情
type nicDropDetail struct {
	NIC   string `json:"nic"`
	Times int    `json:"times"`
	// SpanSeconds 从记录的时刻起，到最后一次看到断开的那次采样；只有一次采样时为 0
	SpanSeconds int64 `json:"spanSeconds"`
}

// nicDropCursors 一个集群各网卡（节点/网卡）记到了哪一次断开（那次采样的时刻）
type nicDropCursors map[string]time.Time

// recordNICDrops 快照里各物理网卡最近断开过、还没记下的，记成变更（时刻是断开的时刻，不是快照的时刻）。
// 断开由 Agent 按同一批采样算，同一次断开每份快照的时刻相同，按时刻认有没有记过；写库失败时下一份再试
func (r *ChangeRecorder) recordNICDrops(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot) {
	if snap.OTel == nil {
		return
	}
	now := snap.FetchedAt
	if now.IsZero() {
		now = r.now()
	}
	var events []database.ChangeEvent
	moved := nicDropCursors{}
	var cursors nicDropCursors
	for i := range snap.OTel.MetricsNodes {
		node := &snap.OTel.MetricsNodes[i]
		for _, nic := range node.Networks {
			if nic.Carrier == nil || len(nic.Carrier.Recent) == 0 {
				continue
			}
			if cursors == nil { // 有断开过的才读库
				if cursors = r.nicDropCursorsOf(ctx, clusterID, now); cursors == nil {
					return
				}
			}
			key := node.NodeName + "/" + nic.Interface
			cursor := cursors[key]
			for _, group := range nicDropGroups(nic.Carrier.Recent, cursor) {
				first, last := group[0], group[len(group)-1]
				if first.At.Sub(cursor) <= nicDropHold && now.Sub(first.At) < nicDropHold {
					break // 刚记过又断：攒着
				}
				events = append(events, database.ChangeEvent{
					ID: r.newID(), ClusterID: clusterID, At: first.Time().UTC(), Kind: KindNodeNICDown, EntityKey: aiops.EntityKey("", "node", node.NodeName),
					Detail: encodeDetail(nicDropDetailOf(nic.Interface, group, nic.Carrier.DownSince)), Source: SourceK8s, Origin: OriginNone,
				})
				cursor = last.At
				moved[key] = cursor
			}
		}
	}
	if len(events) == 0 {
		return
	}
	if err := r.repo.InsertBatch(ctx, events); err != nil {
		log.Error("网卡断开写库失败，下一份快照再试", "cluster", clusterID, "count", len(events), "err", err)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, at := range moved {
		cursors[key] = at
	}
}

// nicDropGroups cursor 之后的断开按时间先后分段，一段从第一次起不超过 nicDropHold
func nicDropGroups(drops []metrics.CarrierDrop, cursor time.Time) [][]metrics.CarrierDrop {
	var groups [][]metrics.CarrierDrop
	for _, d := range drops {
		if !d.At.After(cursor) {
			continue
		}
		if n := len(groups); n > 0 && d.At.Sub(groups[n-1][0].At) <= nicDropHold {
			groups[n-1] = append(groups[n-1], d)
			continue
		}
		groups = append(groups, []metrics.CarrierDrop{d})
	}
	return groups
}

func nicDropDetailOf(nic string, group []metrics.CarrierDrop, downSince *time.Time) map[string]any {
	first, last := group[0], group[len(group)-1]
	times := 0
	for _, d := range group {
		times += d.Times
	}
	detail := map[string]any{"nic": nic, "times": times}
	if span := int64(last.At.Sub(first.Time()) / time.Second); span > 0 {
		detail["spanSeconds"] = span
	}
	if len(group) == 1 && first.Loose() {
		detail["loose"] = true
	}
	if downSince != nil && downSince.Equal(last.At) {
		detail["down"] = true
	}
	return detail
}

// nicDropCursorsOf 这个集群各网卡记到了哪一次；第一次用到时从库里读回，读失败返回 nil（这一轮不记，下一份再试）
func (r *ChangeRecorder) nicDropCursorsOf(ctx context.Context, clusterID string, now time.Time) nicDropCursors {
	r.mu.Lock()
	cursors := r.nicDrops[clusterID]
	r.mu.Unlock()
	if cursors != nil {
		return cursors
	}
	rows, err := r.repo.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, Since: now.Add(-nicDropLookback), Kinds: []string{KindNodeNICDown}, Limit: maxNICDropRows})
	if err != nil {
		log.Warn("读网卡断开的记录失败，这一轮不记", "cluster", clusterID, "err", err)
		return nil
	}
	cursors = nicDropCursors{}
	for _, row := range rows {
		var d nicDropDetail
		if err := json.Unmarshal([]byte(row.Detail), &d); err != nil {
			continue
		}
		key := entityName(row.EntityKey) + "/" + d.NIC
		if at := row.At.Add(time.Duration(d.SpanSeconds) * time.Second); at.After(cursors[key]) {
			cursors[key] = at
		}
	}
	r.mu.Lock()
	r.nicDrops[clusterID] = cursors
	r.mu.Unlock()
	return cursors
}

// describeNICDrop 「节点的网卡断开过」下面的补充：哪块、几次、前后隔多久、记下时连回来没有
func describeNICDrop(d describedDetail) []string {
	phrase := "nicDrops"
	switch {
	case d.Loose:
		phrase = "nicDropLoose"
	case d.SpanSeconds != nil:
		phrase = "nicDropsSpan"
	}
	sub := []string{fill(phrases[phrase], "nic", d.NIC, "times", itoa(d.Times), "span", jobDuration(d.SpanSeconds))}
	if d.Down {
		sub = append(sub, phrases["nicStillDown"])
	}
	return sub
}
