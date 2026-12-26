package memoryfill

import (
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// endKept 怎么结束的记多久（事件还要观察一阵才写成已恢复，那时要用）
const endKept = 24 * time.Hour

// Finding 一个工作负载的内存快到上限
type Finding struct {
	Subject string
	Memory  aiops.MemoryFilling
	// Held 这一轮没采到 Pod，接着用上一次的
	Held bool
	// Quiet 这个工作负载一天之内已经说过一次（漏满、重启、又漏满）：不再开事件
	Quiet bool
}

// Tracker 各集群各容器的内存
type Tracker struct {
	mu       sync.Mutex
	clusters map[string]*clusterMemory
}

// clusterMemory 一个集群里的
type clusterMemory struct {
	round  int64
	series map[string]*series // 命名空间/Pod/容器
	levels map[string]*level  // 主体键 + 容器
	rising map[string]*rising // 在说的那几个容器，键同 series
	ends   map[string]aiops.MemoryEnd
	said   map[string]*said // 各工作负载上一次告诉人是什么时候（said.go）
	// changed 有新开的或结束的：下一次就落库，不等到点
	changed bool
	savedAt time.Time
}

// rising 一个容器正在往上限涨
type rising struct {
	Subject string
	// Told 连着两次都这样判：开始说了
	Told  bool
	Rate  float64 // 开始说的时候每小时涨上限的几分之几
	Cells int     // 按最近多少格判的
	Limit int64
	Facts aiops.MemoryFilling
}

// NewTracker 创建
func NewTracker() *Tracker { return &Tracker{clusters: map[string]*clusterMemory{}} }

func (t *Tracker) of(clusterID string) *clusterMemory {
	c := t.clusters[clusterID]
	if c == nil {
		c = &clusterMemory{series: map[string]*series{}, levels: map[string]*level{}, rising: map[string]*rising{}, ends: map[string]aiops.MemoryEnd{}, said: map[string]*said{}}
		t.clusters[clusterID] = c
	}
	return c
}

// Observe 记下这一份快照里各容器的内存，返回快到上限的工作负载。subjects 是 Pod 归到哪个工作负载（实体键 → 主体键）
func (t *Tracker) Observe(clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, now time.Time) []Finding {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.of(clusterID)
	if slices.ContainsFunc(snap.StaleKinds, func(k cluster.StaleKind) bool { return k.Kind == cluster.StaleKindPods }) {
		return c.findings(true) // 沿用的上一份、或没采到
	}
	c.round++
	cell := cellOf(now)
	for i := range snap.Pods {
		c.observePod(&snap.Pods[i], subjects, cell, now)
	}
	for key, s := range c.series {
		if s.seen != c.round {
			delete(c.series, key)
			c.end(key, aiops.MemoryRestarted, now)
		} else if cell-s.lastCell() > int64(MinRise/Cell) {
			c.end(key, aiops.MemoryNoData, now)
		}
	}
	c.forget(now)
	found := c.findings(false)
	c.decideQuiet(found, now)
	return found
}

func (c *clusterMemory) observePod(p *cluster.Pod, subjects map[string]string, cell int64, now time.Time) {
	if p.IsFinished() || p.Summary.DeletionTimestamp != nil {
		return
	}
	owner := aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)
	if s, ok := subjects[owner]; ok {
		owner = s
	}
	if _, kind, _ := aiops.SplitEntityKey(owner); kind == subject.TypeJob || kind == subject.TypeCronJob {
		return // 跑完就没了的：涨到一半结束是常事
	}
	for i := range p.Containers {
		con := &p.Containers[i]
		limitText := con.Limits["memory"]
		if limitText == "" {
			continue
		}
		key := p.Summary.Namespace + "/" + p.Summary.Name + "/" + con.Name
		s := c.sameStart(key, p, con, limitText, now)
		if s == nil {
			continue
		}
		if s.subject = owner; s.seen == 0 {
			c.limitRaised(s)
			c.changedByHand(s, con, now)
		}
		s.seen = c.round
		usage := con.MemoryUsage
		if usage == "" && len(p.Containers) == 1 {
			usage = p.Status.MemoryUsage
		}
		if bytes, ok := model_v3.ParseMemory(usage); ok && bytes > 0 && s.add(cell, bytes) {
			c.judge(key, owner, s, cell, now)
		}
	}
}

// sameStart 这个容器这一次启动以来的那一串；重启了、换了同名的 Pod、改了上限都从头记。上限认不出为 nil
func (c *clusterMemory) sameStart(key string, p *cluster.Pod, con *cluster.PodContainerDetail, limitText string, now time.Time) *series {
	started := p.Summary.CreatedAt
	if at, ok := con.LastTerminatedAt(); ok && con.RestartCount > 0 {
		started = at
	}
	s := c.series[key]
	if s != nil && s.limitText == limitText && s.Restarts == con.RestartCount && s.Started.Equal(started) {
		return s
	}
	limit, ok := model_v3.ParseMemory(limitText)
	if !ok || limit <= 0 {
		return nil
	}
	if s != nil && s.Limit == limit && s.Restarts == con.RestartCount && s.Started.Equal(started) {
		s.limitText = limitText // 主控重启之后读回来的
		return s
	}
	if s != nil {
		why := aiops.MemoryRestarted
		if s.Restarts != con.RestartCount && con.LastTerminationReason == aiops.ReasonOOMKilled {
			why = aiops.MemoryKilled
		}
		c.end(key, why, now)
	}
	s = &series{Pod: p.Summary.Name, Container: con.Name, Restarts: con.RestartCount, Limit: limit, Started: started, limitText: limitText}
	c.series[key] = s
	return s
}

// judge 满了一格：在说的看是不是停了、什么时候到；没在说的看要不要说
func (c *clusterMemory) judge(key, owner string, s *series, cell int64, now time.Time) {
	l := c.levelOf(owner, s.Container, now)
	view, ok := s.curveOf(cell)
	if !ok {
		return
	}
	r := c.rising[key]
	if r != nil && r.Told {
		c.follow(key, r, s, view, now)
	} else if e, yes := view.judge(l.usual(now)/float64(s.Limit), l.known(now)); !yes || e.middle < TooLate {
		delete(c.rising, key)
	} else if r == nil {
		c.rising[key] = &rising{Subject: owner}
	} else {
		r.Told, r.Rate, r.Cells, r.Limit, r.Facts = true, e.rate, e.cells, s.Limit, s.facts(view, e, now)
		c.changed = true
		delete(c.ends, owner)
	}
	if high, stopped := view.stoppedAt(); stopped {
		l.note(high*float64(s.Limit), now)
	}
}

// follow 在说的那一个：停了、慢了就结束，否则按现在的样子重新估
func (c *clusterMemory) follow(key string, r *rising, s *series, view curve, now time.Time) {
	quiet := int(MinRise / Cell)
	if r.Cells == fullDay {
		quiet = fullDay / 2 // 一整天的里面可能有一段夜里没人用、没怎么漏的
	}
	if view.stopped(quiet, r.Rate) {
		c.end(key, aiops.MemoryStoppedRising, now)
		return
	}
	cells := r.Cells
	if !view.covered(cells) || view.rise(cells, 0) <= 0 {
		return // 断过一阵：等数够了再估
	}
	e := view.reach(max(1-view.now()-view.swing(), 0), cells, cells)
	if e.middle > 2*Ahead {
		c.end(key, aiops.MemorySlower, now)
		return
	}
	since := r.Facts.Since
	r.Facts = s.facts(view, e, now)
	if since.After(cellTime(s.First)) || since.Before(r.Facts.Since) {
		r.Facts.Since = since
	}
}

// end 一个容器不再往上限涨了；这个工作负载里没有别的在涨时记下是怎么结束的
func (c *clusterMemory) end(key, why string, now time.Time) {
	r := c.rising[key]
	delete(c.rising, key)
	if r == nil || !r.Told {
		return
	}
	c.changed = true
	c.ends[r.Subject] = aiops.MemoryEnd{Reason: why, Container: r.Facts.Container, At: now, OldLimitBytes: r.Limit, LimitBytes: r.Limit}
	for _, s := range c.series { // 滚动更新调高上限的：新的 Pod 已经在了
		if s.subject == r.Subject {
			c.limitRaised(s)
		}
	}
}

// limitRaised 新的这个容器上限比刚结束的那个高：是调高了上限，不只是重启
func (c *clusterMemory) limitRaised(s *series) {
	e, ok := c.ends[s.subject]
	if ok && s.Container == e.Container && s.Limit > e.LimitBytes && (e.Reason == aiops.MemoryRestarted || e.Reason == aiops.MemoryLimitRaised) {
		e.Reason, e.LimitBytes = aiops.MemoryLimitRaised, s.Limit
		c.ends[s.subject] = e
	}
}

// findings 各工作负载一条：几个容器一起涨的取最先到的
func (c *clusterMemory) findings(held bool) []Finding {
	var out []Finding
	pods := map[string]map[string]bool{}
	for _, r := range c.rising {
		if !r.Told {
			continue
		}
		if pods[r.Subject] == nil {
			pods[r.Subject] = map[string]bool{}
		}
		pods[r.Subject][r.Facts.Pod] = true
		i := slices.IndexFunc(out, func(f Finding) bool { return f.Subject == r.Subject })
		switch {
		case i < 0:
			out = append(out, Finding{Subject: r.Subject, Memory: r.Facts, Held: held})
		case r.Facts.FullFrom.Before(out[i].Memory.FullFrom) || (r.Facts.FullFrom.Equal(out[i].Memory.FullFrom) && r.Facts.Pod < out[i].Memory.Pod):
			out[i].Memory = r.Facts
		}
	}
	for i := range out {
		out[i].Memory.Pods = len(pods[out[i].Subject])
	}
	slices.SortFunc(out, func(a, b Finding) int { return strings.Compare(a.Subject, b.Subject) })
	return out
}

// EndOf 这个工作负载最近一次是怎么结束的；还在涨、或没有过为 nil
func (t *Tracker) EndOf(clusterID, subjectKey string) *aiops.MemoryEnd {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return nil
	}
	if c.risingOf(subjectKey) != nil {
		return nil
	}
	if e, ok := c.ends[subjectKey]; ok {
		return &e
	}
	return nil
}

// Now 这个工作负载现在的几个数；不在涨为 nil
func (t *Tracker) Now(clusterID, subjectKey string) *aiops.MemoryFilling {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.clusters[clusterID]; c != nil {
		return c.risingOf(subjectKey)
	}
	return nil
}

func (c *clusterMemory) risingOf(subjectKey string) *aiops.MemoryFilling {
	for _, f := range c.findings(false) {
		if f.Subject == subjectKey {
			return &f.Memory
		}
	}
	return nil
}
