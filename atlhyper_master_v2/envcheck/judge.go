package envcheck

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// Facts 判一次要的事实
type Facts struct {
	ClusterID string
	Snapshot  *cluster.ClusterSnapshot // nil = 还没有收到过
	Online    bool                     // Station 现在连着
	Freshness *model.FreshnessResponse // nil = 没读到
	// Hosts 各域名从外面探测的结果；HostsKnown 为假 = 没有问到（⛔ 不当成没有域名）
	Hosts      []model.ProbeHostStatus
	HostsKnown bool
	// Machines 不在 K8s 里、归在这个集群下面看的机器
	Machines Machines
}

// Machines 登记了几台；其中从来没有收到过数据的几台、没有声音的是哪几台（平时会关机的不算）
type Machines struct {
	Total, Waiting int
	Silent         []string
	// Logs、Docker 收着日志的、看得到 Docker 的各几台
	Logs, Docker int
	// Unread 选了要收、却读不了的；Dropped 日志写得太多、最近一小时有没存下来的
	Unread, Dropped []string
}

// reach 监控数据那一层现在怎么样：它不好时，某一样没收到说明不了什么
type reach int

const (
	reachOK       reach = iota
	reachStarting       // 刚装好，第一批还没到
	reachDown           // 以前有，现在断了
	reachNone           // 没有装
)

// check 判的过程：往四类里放
type check struct {
	Facts
	otel  *cluster.OTelSnapshot
	env   *cluster.Environment
	reach reach
	out   *model.EnvironmentCheck
}

// Judge 一份事实判一遍
func Judge(f Facts) model.EnvironmentCheck {
	out, _ := judge(f)
	return out
}

// judge 另给有数据的那几样（arriving）：有一部分不对的只列在「要留意」里，不再写一行「正常」，但不能说它没有数据
func judge(f Facts) (out model.EnvironmentCheck, arriving map[string]bool) {
	out = model.EnvironmentCheck{ClusterID: f.ClusterID, Tags: []model.Phrase{}, Todo: []model.EnvironmentItem{}, Attention: []model.EnvironmentItem{},
		Fine: []model.EnvironmentRow{}, Absent: []model.EnvironmentRow{}, Unknown: []model.EnvironmentRow{}}
	if f.Snapshot == nil {
		out.Summary = model.NewPhrase(model.EnvSummaryWaiting, nil)
		return out, nil
	}
	at := f.Snapshot.FetchedAt.UTC().Format(time.RFC3339)
	out.CheckedAt = &at
	c := &check{Facts: f, otel: f.Snapshot.OTel, env: f.Snapshot.Environment, out: &out}
	c.reach = c.telemetryReach()

	out.Tags = c.tags()
	c.k8s()
	c.telemetry()
	c.ingress()
	c.logs()
	c.traces()
	c.stranded()
	c.nodes()
	c.containers()
	c.volumes()
	c.probes()
	c.drops()
	c.machines()
	c.store()
	c.station()
	c.absent()
	// 要看一眼的在前，只是说一声的在后
	slices.SortStableFunc(out.Attention, func(a, b model.EnvironmentItem) int { return toneOrder(a.Tone) - toneOrder(b.Tone) })
	out.Summary = c.summary(at)
	return out, c.keepOnePlace()
}

// keepOnePlace 一样东西只在一处：要处理、要留意里有的，不再在「正常」里写一行。返回去掉之前「正常」里有哪几样
func (c *check) keepOnePlace() map[string]bool {
	arriving, raised := map[string]bool{}, map[string]bool{}
	for _, it := range slices.Concat(c.out.Todo, c.out.Attention) {
		raised[it.Key] = true
	}
	for _, r := range c.out.Fine {
		arriving[r.Key] = true
	}
	c.out.Fine = slices.DeleteFunc(c.out.Fine, func(r model.EnvironmentRow) bool { return raised[r.Key] })
	return arriving
}

func toneOrder(t model.Tone) int {
	if t == model.ToneUnknown {
		return 1
	}
	return 0
}

func (c *check) summary(at string) model.Phrase {
	todo, attention := len(c.out.Todo), len(c.out.Attention)
	counts := map[string]any{"todo": todo, "attention": attention}
	switch {
	case !c.Online:
		return model.NewPhrase(model.EnvSummaryOffline, map[string]any{"at": at})
	case c.reach == reachStarting:
		return model.NewPhrase(model.EnvSummaryUnknown, nil)
	case todo > 0 && attention > 0:
		return model.NewPhrase(model.EnvSummaryBoth, counts)
	case todo > 0:
		return model.NewPhrase(model.EnvSummaryTodo, map[string]any{"todo": todo})
	case attention > 0:
		return model.NewPhrase(model.EnvSummaryAttention, map[string]any{"attention": attention})
	}
	return model.NewPhrase(model.EnvSummaryOK, nil)
}

// telemetryReach 监控数据那一层：机器的指标是主动去抓的，几十秒一次，它没有就是没有收到，不会是「没人用」
func (c *check) telemetryReach() reach {
	if c.Snapshot.TelemetryNotInstalled() {
		return reachNone
	}
	if c.otel == nil {
		return reachStarting
	}
	if !c.Online {
		return reachOK // 说的是断之前的样子
	}
	switch signalOf(c.Freshness, "metrics").Status {
	case model.FreshnessStale:
		return reachDown
	case model.FreshnessAbsent:
		// 装了每台机器上的 Agent、还没到该送到的时候：第一批还在路上
		if c.otel.NodeAgentsInstalled && !c.otel.NodeMetricsOverdue && len(c.otel.MetricsNodes) == 0 {
			return reachStarting
		}
	}
	return reachOK
}

// signalOf 一样数据最近一次什么时候到；没读到时是空的（各处按「不知道」处理）
func signalOf(f *model.FreshnessResponse, signal string) model.SignalFreshnessItem {
	if f != nil {
		for _, s := range f.Signals {
			if s.Signal == signal {
				return s
			}
		}
	}
	return model.SignalFreshnessItem{Signal: signal}
}

func say(code string, params ...any) model.Phrase {
	m := map[string]any{}
	for i := 0; i+1 < len(params); i += 2 {
		m[params[i].(string)] = params[i+1]
	}
	return model.NewPhrase(code, m)
}

func (c *check) fine(key string, text model.Phrase) {
	c.out.Fine = append(c.out.Fine, model.EnvironmentRow{Key: key, Text: text})
}

func (c *check) none(key string, text model.Phrase) {
	c.out.Absent = append(c.out.Absent, model.EnvironmentRow{Key: key, Text: text})
}

func (c *check) unknown(key string, text model.Phrase) {
	c.out.Unknown = append(c.out.Unknown, model.EnvironmentRow{Key: key, Text: text})
}

// item 要做的、要留意的一样；missing 为空串 = 不缺数据
func item(key string, tone model.Tone, tag, why model.Phrase, how *model.EnvironmentHow, missing string) model.EnvironmentItem {
	it := model.EnvironmentItem{Key: key, About: map[string]any{}, Tag: tag, Tone: tone, Why: why, How: how}
	if missing != "" {
		p := say(missing)
		it.Missing = &p
	}
	return it
}

func (c *check) todo(it model.EnvironmentItem) { c.out.Todo = append(c.out.Todo, it) }

func (c *check) attention(it model.EnvironmentItem) { c.out.Attention = append(c.out.Attention, it) }

// cannotTell 监控数据那一层不好时，一样数据没有收到说明不了什么：没装的不提（上面已经说了没装），断了、还没到的写不知道
func (c *check) cannotTell(key string) bool {
	switch c.reach {
	case reachStarting:
		c.unknown(key, say(model.EnvStarting))
	case reachDown:
		c.unknown(key, say(model.EnvTelemetryGone))
	case reachNone:
	default:
		return false
	}
	return true
}

// maxNamed 一句话里最多点名几个
const maxNamed = 5

func firstFew(names []string) []string { return names[:min(len(names), maxNamed)] }
