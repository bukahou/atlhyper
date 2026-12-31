package enricher

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// fakeNodeHistory 节点历史（经 Agent 的 get_history）：按节点回各项曲线；err 不为空时一律失败；block 时等到时限
type fakeNodeHistory struct {
	mu     sync.Mutex
	series map[string]map[string][]metrics.Point
	err    error
	block  bool
	asked  []command.QueryMetricsParams
	ttls   []time.Duration
}

func (f *fakeNodeHistory) RunInto(ctx context.Context, _, action string, q command.QueryParams, ttl time.Duration, out any) error {
	p, _ := q.(command.QueryMetricsParams)
	if p.SubAction == command.MetricsProgramUsage {
		*(out.(*metrics.ProgramUsage)) = metrics.ProgramUsage{Reported: true, Alive: true}
		return nil
	}
	f.mu.Lock()
	f.asked = append(f.asked, p)
	f.ttls = append(f.ttls, ttl)
	f.mu.Unlock()
	if action != command.ActionQueryMetrics {
		return errors.New("不是节点历史的那条指令")
	}
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if f.err != nil {
		return f.err
	}
	*(out.(*map[string][]metrics.Point)) = f.series[p.NodeName]
	return nil
}

// historyUsed 节点 n1 在 [from, to) 每分钟一点的内存使用率（从 a 线性升到 b），CPU 恒为 30
func historyUsed(from, to time.Time, a, b float64) map[string][]metrics.Point {
	var mem, cpu []metrics.Point
	n := int(to.Sub(from) / time.Minute)
	for i := 0; i < n; i++ {
		at := from.Add(time.Duration(i) * time.Minute)
		mem = append(mem, metrics.Point{Timestamp: at, Value: a + (b-a)*float64(i)/float64(n)})
		cpu = append(cpu, metrics.Point{Timestamp: at, Value: 30})
	}
	return map[string][]metrics.Point{"memory": mem, "cpu": cpu, "disk": {}}
}

// 快照盖住了「起点前 2 小时到起点后 30 分钟」：不查 Agent；节点那一节的时间段是前 2 小时到后 30 分钟，Pod 曲线仍是前后各 30 分钟
func TestNodeHistory_SnapshotCoversNoQuery(t *testing.T) {
	snap := resourceSnapshot()
	var pts []cluster.NodeMetricsPoint
	for i := 0; i <= 130; i++ {
		pts = append(pts, cluster.NodeMetricsPoint{Timestamp: resRound.Add(-2*time.Hour + time.Duration(i)*time.Minute), MemPct: 70, CPUPct: 20})
	}
	snap.OTel.NodeMetricsSeries[0].Points = pts
	hist := &fakeNodeHistory{}
	pods := &fakePodSeries{}
	ev := gatherResources(context.Background(), resourceInput{entities: podEntities("cache-0"), round: resRound, now: resRound.Add(10 * time.Minute),
		snap: snap, podSeries: pods, nodeHistory: hist})
	if len(hist.asked) != 0 {
		t.Errorf("快照盖得住不查 Agent：%+v", hist.asked)
	}
	got := ev.renderNodes(time.UTC)
	for _, want := range []string{"共 131 点", "2026-12-08T00:00:00+00:00", "起点前 2 小时到后 30 分钟", "事件 Pod 自己的内存（这一轮起点前后各 30 分钟"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "节点历史") || strings.Contains(got, "更早的") {
		t.Errorf("快照盖住时不提节点历史：\n%s", got)
	}
}

// 快照只留了起点前 30 分钟起的：经 Agent 查一次节点历史（get_history，回看到起点前 2 小时，按 5 分钟取整），
// 快照盖住的部分用快照、更早的用节点历史，合起来算走势
func TestNodeHistory_QueriedWhenSnapshotShort(t *testing.T) {
	now := resRound.Add(10 * time.Minute)
	from := resRound.Add(-2 * time.Hour)
	// 节点历史回的比要的多（与快照重叠的那段不用）：起点处已用 40%（可用 60%），一路升
	hist := &fakeNodeHistory{series: map[string]map[string][]metrics.Point{"n1": historyUsed(from, resRound.Add(-25*time.Minute), 40, 70)}}
	ev := gatherResources(context.Background(), resourceInput{entities: podEntities("cache-0"), round: resRound, now: now,
		snap: resourceSnapshot(), podSeries: &fakePodSeries{}, nodeHistory: hist})
	if len(hist.asked) != 1 {
		t.Fatalf("盖不住时查一次：%+v", hist.asked)
	}
	p := hist.asked[0]
	if p.SubAction != command.MetricsGetHistory || p.NodeName != "n1" || p.Since != (2*time.Hour+10*time.Minute).String() {
		t.Errorf("查的是节点历史、时间段对：%+v", p)
	}
	if hist.ttls[0] <= 0 {
		t.Error("节点历史要缓存")
	}
	got := ev.renderNodes(time.UTC)
	for _, want := range []string{"共 131 点", "2026-12-08T00:00:00+00:00", "持续下降", "可用内存：起 60.0%", "止 5.0%", "2026-12-08T01:30:00+00:00 之前的来自节点历史"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
}

// 查节点历史失败或超时：写明拿不到与原因，⛔ 当成平稳；快照里那一段照样给
func TestNodeHistory_FailureWritten(t *testing.T) {
	now := resRound.Add(10 * time.Minute)
	in := resourceInput{entities: podEntities("cache-0"), round: resRound, now: now, snap: resourceSnapshot(), podSeries: &fakePodSeries{}}

	in.nodeHistory = &fakeNodeHistory{err: errors.New("agent query failed")}
	got := gatherResources(context.Background(), in).renderNodes(time.UTC)
	if !strings.Contains(got, "共 41 点") || !strings.Contains(got, "2026-12-08T00:00:00+00:00 – 2026-12-08T01:30:00+00:00 拿不到（查节点历史失败）") {
		t.Errorf("部分拿不到：\n%s", got)
	}

	in.round = resRound.Add(-5 * time.Hour)
	got = gatherResources(context.Background(), in).renderNodes(time.UTC)
	if !strings.Contains(got, "这台节点这段时间的资源数据拿不到") || !strings.Contains(got, "查节点历史失败") || strings.Contains(got, "平稳") {
		t.Errorf("全拿不到：\n%s", got)
	}

	in.round = resRound
	in.nodeHistory = &fakeNodeHistory{block: true}
	short, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond) // 节点历史的时限从调用方的期限继承
	defer cancel()
	if got = gatherResources(short, in).renderNodes(time.UTC); !strings.Contains(got, "拿不到（查节点历史超时") {
		t.Errorf("超时：\n%s", got)
	}

	in.nodeHistory = nil
	if got := gatherResources(context.Background(), in).renderNodes(time.UTC); !strings.Contains(got, "拿不到（没有接上节点历史）") {
		t.Errorf("没接上：\n%s", got)
	}

	// 起点早于能回看的范围：不查，写明
	far := &fakeNodeHistory{}
	in.nodeHistory, in.round = far, now.Add(-nodeHistoryMaxSince)
	if got := gatherResources(context.Background(), in).renderNodes(time.UTC); len(far.asked) != 0 || !strings.Contains(got, "节点历史只回看") {
		t.Errorf("太早的不查（查了 %d 次）：\n%s", len(far.asked), got)
	}
}

// 这一段完全不在快照里（隔了几个小时的复盘）：全部来自节点历史，⛔ 写成「之后的是快照里」
func TestNodeHistory_AllFromHistory(t *testing.T) {
	round := resRound.Add(-3 * time.Hour)
	from := round.Add(-2 * time.Hour)
	hist := &fakeNodeHistory{series: map[string]map[string][]metrics.Point{"n1": historyUsed(from, round.Add(31*time.Minute), 40, 70)}}
	got := gatherResources(context.Background(), resourceInput{entities: podEntities("cache-0"), round: round, now: resRound.Add(10 * time.Minute),
		snap: resourceSnapshot(), podSeries: &fakePodSeries{}, nodeHistory: hist}).renderNodes(time.UTC)
	if len(hist.asked) != 1 || !strings.Contains(got, "全部来自节点历史（每 1 分钟一点）") || strings.Contains(got, "快照里") || strings.Contains(got, "拿不到") {
		t.Errorf("全部来自节点历史：\n%s", got)
	}
}
