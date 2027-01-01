package atlhyper_master_v2

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/fnv"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// detectionPlay 一个情形正在放：重放工具（真的库与各服务）+ 一个小集群
type detectionPlay struct {
	*flowRig
	w *sceneWorld
	c *flowCluster
	// broke 从什么时候起出事；healed 什么时候修好（零 = 一直没好）
	broke, healed time.Time
	// second 另一件不相干的事什么时候出的（零 = 与第一件同时）；fine 中间好过的几段（坏一阵好一阵的）
	second time.Time
	fine   []flowSpan
	// worst 修好之前那一刻的事件列表（归并视图）
	worst []*aiops.Incident
}

// flowSpan 一段时间 [from, to)
type flowSpan struct{ from, to time.Time }

const (
	liveStep = 10 * time.Second // 出事前后照 Agent 默认的 10 秒一份
	// steadyStep 变化不大的一段 30 秒一份：遥测本来就 30 秒刷新一次，服务的读数一个不少
	steadyStep = 30 * time.Second
	// coarseStep 整天整周的一段一分钟一份（不超过状态机容许的 90 秒空档）。基线学的点少一半、跟得更慢，
	// 平时的起伏只会比真的更容易算成异常
	coarseStep = time.Minute
	// usualBefore 出事之前放多久平时：服务的读数 30 秒一个，学满 100 个要 50 分钟；最后一段按 10 秒一份，基线记的是最近几十个点
	usualBefore = 75 * time.Minute
	usualLive   = 10 * time.Minute
	// shortUsual 短一些的平时：刚够学满，最后 5 分钟按 10 秒一份
	shortUsual = time.Hour
)

// playDetection 放一个情形：先把平时放够（基线学满），再出事
func playDetection(t *testing.T, sc detectionScenario) (out detectionOutcome) {
	seed := fnv.New64a()
	seed.Write([]byte(sc.name)) // 随机起伏的种子跟着名字走：加减情形不影响别的情形
	synctest.Test(t, func(t *testing.T) {
		start := sc.startHour
		if start == 0 {
			start = 9
		}
		time.Sleep(time.Until(time.Now().Truncate(24 * time.Hour).Add(2*24*time.Hour + time.Duration(start*float64(time.Hour))))) // 周一
		w := newSceneWorld(seed.Sum64())
		if sc.world != nil {
			sc.world(w)
		}
		p := &detectionPlay{flowRig: newProbedFlowRig(t, w.probedBy()), w: w}
		skipFsync(t, p.db.Conn)
		p.planner.Stop() // 剧本里的调查不给改动，没有方案：它的定时任务停掉，省得空转
		if w.twin == nil && !slices.ContainsFunc(w.apps, func(a *sceneApp) bool { return a.host != "" }) && !w.hasDataDisks() && len(w.redis) == 0 {
			p.conditions.Stop() // 没有对外的域名与数据盘，自带条件没有东西可判
		}
		p.c = &flowCluster{id: "east", run: "run-1", born: w.born, extra: func(snap *cluster.ClusterSnapshot, now time.Time) {
			p.noteRisks(now)
			w.attach(snap, now)
			p.c.held = !w.road.send(snap, now)
		}}
		p.clusters = []*flowCluster{p.c}
		if west := w.twin; west != nil {
			p.clusters = append(p.clusters, &flowCluster{id: "west", run: "run-1", born: west.born, extra: west.attach})
		}
		if sc.usual > 0 && sc.usual < usualBefore {
			p.steady(sc.usual - usualLive/2)
			p.live(usualLive / 2)
		} else {
			if sc.usual > usualBefore {
				p.coarse(sc.usual - usualBefore)
			}
			p.steady(usualBefore - usualLive)
			p.live(usualLive)
		}
		p.broke = time.Now()
		sc.play(p)
		out = p.outcome()
	})
	return out
}

// skipFsync 测试的库不等落盘：先开好几个连接、各自关掉同步写，之后都用它们
func skipFsync(t *testing.T, pool *sql.DB) {
	conns := make([]*sql.Conn, 4)
	pool.SetMaxIdleConns(len(conns))
	for i := range conns {
		conn, err := pool.Conn(t.Context())
		if err == nil {
			_, err = conn.ExecContext(t.Context(), "PRAGMA synchronous = OFF")
		}
		if err != nil {
			t.Fatal(err)
		}
		conns[i] = conn
	}
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// live / steady 按 10 秒、30 秒一份快照放这么久
func (p *detectionPlay) live(d time.Duration)   { p.run(d, liveStep) }
func (p *detectionPlay) steady(d time.Duration) { p.run(d, steadyStep) }

// coarse 一分钟一份，中间补一次心跳（超过 45 秒没有心跳算失联）
func (p *detectionPlay) coarse(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(coarseStep / 2) {
		p.round()
		time.Sleep(coarseStep / 2)
		p.must(p.proc.ProcessHeartbeat(p.c.id, "v1.0.0"))
		p.settle()
	}
}

// heal 修好了：各工作负载回到平时的样子
func (p *detectionPlay) heal() {
	p.healed, p.w.cutOff = time.Now(), nil
	for _, a := range p.w.apps {
		a.rate, a.slower, a.fails, a.logErrors, a.heap, a.oneSlow, a.usage, a.memory = nil, nil, nil, nil, nil, nil, nil, nil
	}
}

// agentGone Agent 这么久没有动静（快照与心跳都没有，查询也没人答），回来时是新的进程
func (p *detectionPlay) agentGone(d time.Duration) {
	p.c.silent, p.w.awayFrom = true, time.Now()
	p.w.setOffline(true)
	p.live(d)
	p.c.silent, p.c.run, p.c.seq, p.w.awayTo, p.w.justStarted = false, p.c.run+"+", 0, time.Now(), true
	p.w.setOffline(false)
}

func (w *sceneWorld) setOffline(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.offline = on
}

// ExecuteCommandSync 自带检测经 Agent 查探测结果（probes.CommandRunner）
func (w *sceneWorld) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.offline {
		return nil, errors.New("agent offline")
	}
	if w.queriesFail {
		return &command.Result{Success: false, Code: command.CodeUnavailable, Error: "query failed"}, nil
	}
	var out any
	switch sub, _ := req.Params["sub_action"].(string); sub {
	case command.ProbesLatest:
		rows := []probe.HostLatest{}
		for host, attempts := range w.attempts {
			one := probe.HostLatest{Host: host, Attempts: attempts}
			if until, ok := w.certs[host]; ok && time.Now().Before(until) {
				one.CertNotAfter = until.UTC().Format(time.RFC3339)
			}
			rows = append(rows, one)
		}
		slices.SortFunc(rows, func(a, b probe.HostLatest) int { return strings.Compare(a.Host, b.Host) })
		out = rows
	case command.ProbesFirstOpened:
		rows := []probe.FirstOpened{}
		for host := range w.attempts {
			rows = append(rows, probe.FirstOpened{Host: host, At: w.born.UTC().Format(time.RFC3339)})
		}
		slices.SortFunc(rows, func(a, b probe.FirstOpened) int { return strings.Compare(a.Host, b.Host) })
		out = rows
	default:
		return &command.Result{Success: false, Code: command.CodeInvalidParams, Error: "unexpected " + sub}, nil
	}
	raw, err := json.Marshal(out)
	return &command.Result{Success: err == nil, Output: string(raw)}, err
}

// openedIncident 一起事件从开到最后的样子
type openedIncident struct {
	id, subject, severity string
	at                    time.Time
	escalated             bool
	// recovered 每次写成「已恢复」的时刻；lost 按失联关闭的时刻
	recovered []time.Time
	// said 说的每一段从什么时候坏到什么时候
	said     []saidSpan
	lost     time.Time
	recurred int
	// expected 开的时候算计划内的中断（不通知）；overdue 后来转成正常故障的时刻
	expected bool
	overdue  time.Time
	// under 修好的那一刻归在哪一起下面（源头那一起的编号）；空 = 自己就是源头
	under string
	// group 修好的那一刻与别的几起同在哪一组（同一次发布、同一台节点……）；空 = 没有
	group string
}

// faultFrom 从什么时候起当故障管：计划内的从转成正常故障起，一直没转的不当故障（零）
func (inc *openedIncident) faultFrom() time.Time {
	if inc.expected {
		return inc.overdue
	}
	return inc.at
}

// detectionOutcome 放完之后平台做了什么
type detectionOutcome struct {
	broke, healed, second time.Time
	calm                  []flowSpan
	// parties 修好的那一刻（没修好就到最后）各起事件在哪一组：事件号 → 组（连在一起的几起里编号最小的）
	parties   map[string]string
	incidents []*openedIncident // 按开的先后；同一轮开的按对象排
	early     []*openedIncident // 出事之前（平时）就开了的
	told      []flowLine        // 出事之后发出去的通知
	toldEarly int
	// joins 归组的每一次变化（只放一个情形时打出来看）
	joins []flowLine
}

// fine 中间好过的那几段里
func (out detectionOutcome) fine(at time.Time) bool {
	return slices.ContainsFunc(out.calm, func(s flowSpan) bool { return !at.Before(s.from) && at.Before(s.to) })
}

func (p *detectionPlay) outcome() detectionOutcome {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := detectionOutcome{broke: p.broke, healed: p.healed, second: p.second, calm: p.fine, parties: map[string]string{}}
	byID := map[string]*openedIncident{}
	under, groups := map[string]string{}, map[string]string{}
	for _, l := range p.lines {
		if l.what == "notify" {
			if l.at.Before(p.broke) {
				out.toldEarly++
			} else {
				out.told = append(out.told, l)
			}
			continue
		}
		if before := p.healed.IsZero() || !l.at.After(p.healed); before {
			switch d := l.detail.(type) {
			case aiops.IncidentLink:
				under[d.IncidentID] = d.RootIncidentID
				out.joins = append(out.joins, flowLine{at: l.at, subject: d.Subject, what: "归到", detail: p.subjects[d.RootIncidentID]})
			case aiops.IncidentCoGroupMember:
				if !d.Closed {
					groups[d.IncidentID] = d.GroupID
					out.joins = append(out.joins, flowLine{at: l.at, subject: d.Subject, what: "同组 " + d.Rule, detail: p.subjects[d.GroupID]})
				}
			}
		}
		t, ok := l.detail.(aiops.IncidentTransition)
		if !ok {
			continue
		}
		inc := byID[t.IncidentID]
		if inc == nil {
			inc = &openedIncident{id: t.IncidentID, subject: t.SubjectKey, at: l.at, expected: t.Expected != nil}
			byID[t.IncidentID] = inc
			if l.at.Before(p.broke) {
				out.early = append(out.early, inc)
			} else {
				out.incidents = append(out.incidents, inc)
			}
		}
		inc.severity, inc.said = t.Severity, noteSaid(inc.said, t)
		switch t.Kind {
		case aiops.TransitionEscalated:
			inc.escalated = true
		case aiops.TransitionRecoveryStarted:
			inc.recovered = append(inc.recovered, l.at)
		case aiops.TransitionRecurred:
			inc.recurred++
		case aiops.TransitionExpectedOverdue:
			inc.overdue = l.at
		case aiops.TransitionClosedStale:
			inc.lost = l.at
		}
	}
	for id, inc := range byID {
		inc.under, inc.group, out.parties[id] = under[id], groups[id], id
	}
	for range byID { // 连在一起的都记成其中最小的编号
		for id := range byID {
			for _, other := range []string{under[id], groups[id]} {
				if _, known := byID[other]; known {
					least := min(out.parties[id], out.parties[other])
					out.parties[id], out.parties[other] = least, least
				}
			}
		}
	}
	slices.SortStableFunc(out.incidents, func(a, b *openedIncident) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		return strings.Compare(a.subject, b.subject)
	})
	return out
}
