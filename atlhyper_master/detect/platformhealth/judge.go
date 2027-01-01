package platformhealth

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// checksStaleAfter 检查结果比快照旧这么多就不当依据（循环卡住了）：约四轮
const checksStaleAfter = 4*cluster.PlatformCheckInterval + 10*time.Second

// round 判一份快照要用的
type round struct {
	snap       *cluster.ClusterSnapshot
	checks     *cluster.PlatformChecks
	recovering map[string]bool // 不就绪、刚重启回来的节点
	ready      map[string]bool // 快照里 Ready 的节点
	nodesStale bool            // 节点列表这一轮没采到，是上几轮的
	now        time.Time
	// dnsSubject 上一次认出的 DNS 工作负载：Pod 列表这一轮没采到时接着用，不换对象
	dnsSubject string
	// answered 主控见它答过的 API server 与 DNS 地址（endpointKey）
	answered map[string]bool
	// datastore K8s 自己的数据不在 etcd 里（k3s 默认的 SQLite 等）
	datastore bool
}

// verdict 一项的判断：页面上的一行、这一轮的不正常
type verdict struct {
	row    model.PlatformRow
	faults []aiops.PlatformFault
	// unknown 这一项（整项）没查到：上一轮的不正常先留着
	unknown bool
	// unknownNodes 只有这几台没查到
	unknownNodes map[string]bool
}

func newRound(snap *cluster.ClusterSnapshot, recovering map[string]bool, now time.Time) round {
	r := round{snap: snap, checks: snap.Platform, recovering: recovering, ready: map[string]bool{}, now: now}
	for i := range snap.Nodes {
		r.ready[snap.Nodes[i].Summary.Name] = snap.Nodes[i].IsReady()
	}
	for _, k := range snap.StaleKinds {
		r.nodesStale = r.nodesStale || k.Kind == cluster.StaleKindNodes
	}
	return r
}

// nodeAway 这台节点不就绪、刚回来，或已经不在集群里：它身上的不通不另说。
// 节点列表整个没采到时（etcd 出事正是这样）不算不在
func (r round) nodeAway(node string) bool {
	if node == "" || len(r.ready) == 0 {
		return false
	}
	return !r.ready[node] || r.recovering[node]
}

// agentNow Agent 的时钟此刻的时刻：检查与节点指标的时刻都是它记的
func (r round) agentNow() time.Time {
	if r.snap.FetchedAt.IsZero() {
		return r.now
	}
	return r.snap.FetchedAt
}

// unusable 整份检查用不了的原因；能用时 ok
func (r round) unusable() (phrase model.Phrase, bad bool) {
	switch {
	case r.checks == nil:
		return model.NewPhrase(model.PlatformUnknownOldAgent, nil), true
	case r.checks.CheckedAt.IsZero():
		return model.NewPhrase(model.PlatformUnknownStarting, nil), true
	}
	if age := r.agentNow().Sub(r.checks.CheckedAt); age > checksStaleAfter {
		return model.NewPhrase(model.PlatformUnknownStale, map[string]any{"minutes": int(age.Minutes())}), true
	}
	return model.Phrase{}, false
}

func unknownRow(key string, text model.Phrase) model.PlatformRow {
	return model.PlatformRow{Key: key, Tone: model.ToneUnknown, Text: text}
}

func rowOf(key string, tone model.Tone, code string, params map[string]any) model.PlatformRow {
	return model.PlatformRow{Key: key, Tone: tone, Text: model.NewPhrase(code, params)}
}

// judgeChecks 按 Agent 报来的事实判节点之间、etcd、DNS
func judgeChecks(r round) (network, etcd, dns verdict) {
	if why, bad := r.unusable(); bad {
		return verdict{row: unknownRow(model.PlatformRowNodeNetwork, why), unknown: true},
			verdict{row: r.names().named(unknownRow(model.PlatformRowEtcd, why)), unknown: true},
			verdict{row: unknownRow(model.PlatformRowDNS, why), unknown: true}
	}
	o := newOutlook(r)
	network = judgeNetwork(r, &o)
	return network, judgeEtcd(r, o), judgeDNS(r, o)
}

func nodeSubject(node string) string { return aiops.EntityKey("", "node", node) }

// sinceOr 从什么时候开始；没带时按这一轮算
func sinceOr(at *time.Time, now time.Time) time.Time {
	if at == nil || at.IsZero() {
		return now
	}
	return *at
}

// worstTone 四行里最重的
func worstTone(rows []model.PlatformRow) model.Tone {
	rank := map[model.Tone]int{model.ToneOK: 0, model.ToneUnknown: 1, model.ToneWarn: 2, model.ToneCrit: 3}
	worst := model.ToneOK
	for _, row := range rows {
		if rank[row.Tone] > rank[worst] {
			worst = row.Tone
		}
	}
	return worst
}

// msText 毫秒写成话：一秒以上写秒
func msText(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f 秒", ms/1000)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", ms), ".0") + " 毫秒"
}
