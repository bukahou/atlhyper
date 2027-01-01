package atlhyper_master_v2

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/service/query"
)

// 一个原因弄坏一片：事件列表几行、发几条通知、自动调查几次、算作哪一种

// notReadyFor 从 at 起就绪探测不过，过 lasts 又好了；容器照常在跑
func notReadyFor(at time.Time, lasts time.Duration, before podLife) podLife {
	broken := losesReady(at, before)
	return func(now time.Time) podFace {
		if back := at.Add(lasts); !now.Before(back) {
			return running(back)
		}
		return broken(now)
	}
}

// drops 这个应用现在的 Pod 从 at 起就绪探测都不过，过 lasts 又好了
func (p *detectionPlay) drops(name string, at time.Time, lasts time.Duration) {
	p.w.app(name).everyPod(func(before podLife) podLife { return notReadyFor(at, lasts, before) })
}

// 都要连集群外面同一个数据库的三个，分在三个命名空间
var outsiders = []string{"billing", "contacts", "gallery"}

// edgeWorld 从外面进来都经过一个隧道组件，好些对外的站点，另有三个要连集群外面的工作负载
func edgeWorld(sites int) func(w *sceneWorld) {
	return func(w *sceneWorld) {
		w.add(&sceneApp{ns: "edge", name: "tunnel", want: 1, failing: -1})
		for i, name := range outsiders {
			w.add(&sceneApp{ns: []string{"pay", "crm", "media"}[i], name: name, want: 1, rps: 0.4, swing: 0.3, medianMs: 40})
		}
		for i := range sites {
			name := fmt.Sprintf("site-%02d", i+1)
			w.add(&sceneApp{ns: "sites", name: name, want: 1, rps: 0.1, swing: 0.3, medianMs: 30, host: name + ".example.com"})
		}
	}
}

// declareTunnel 集群设置里声明：从外面进来都经过隧道组件
func (p *detectionPlay) declareTunnel() {
	_, err := p.db.EntryComponents.Create(context.Background(), &database.EntryComponent{ClusterID: p.c.id, Namespace: "edge", Kind: "Deployment", Name: "tunnel", CreatedBy: "alice", CreatedAt: time.Now()}, 20)
	p.must(err)
}

// oneCauseSeen 放完之后人看到的
type oneCauseSeen struct {
	rows    []*aiops.Incident // 事件列表（归并视图），计划内的不算
	told    []flowLine
	studied []string // 自动深入调查了哪几起
}

func (p *detectionPlay) seen() (s oneCauseSeen) {
	rows, _, err := p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: p.c.id, From: p.broke.Add(-10 * time.Minute), Grouped: true, Expected: aiops.ExpectedExclude, Limit: 100})
	p.must(err)
	s.rows = rows
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.lines {
		switch {
		case l.at.Before(p.broke):
		case l.what == "notify":
			s.told = append(s.told, l)
		case strings.HasPrefix(l.what, "investigate"):
			if !slices.Contains(s.studied, l.subject) { // 同一起升级时照平时的规矩会再看一次，不另算
				s.studied = append(s.studied, l.subject)
			}
		}
	}
	return s
}

// spreadOf 一起事件的「怎么传开的」：名字 → 写成什么
func (p *detectionPlay) spreadOf(id string) map[string]string {
	q := query.NewQueryService(query.QueryServiceDeps{Store: p.store, AIOpsEngine: p.engine, ChangeEventRepo: p.db.ChangeEvents, AdminRepos: query.AdminRepos{Command: p.db.Command}})
	c, err := q.GetIncidentChain(context.Background(), id, time.Now())
	p.must(err)
	roles := map[string]string{}
	for _, row := range c.Spread.Rows {
		if roles[row.Name] == "" { // 工作负载与它自己的服务同名：看排在前面的
			roles[row.Name] = row.Role
		}
	}
	return roles
}

func (s oneCauseSeen) describe(broke time.Time) string {
	var b, b2 strings.Builder
	fmt.Fprintf(&b, "列表 %d 行，通知 %d 条，自动深入调查 %d 起\n", len(s.rows), len(s.told), len(s.studied))
	for _, r := range s.rows {
		if b := r.Blamed; b != nil {
			fmt.Fprintf(&b2, "  %s 是 %s 带的：失败 %v，平时 %v 毫秒 %v%%，现在 %v 毫秒 %v%%，占 %d%%，%d 个调用方里 %d 个坏\n", r.Subject, b.Key(), b.Failing, b.UsualMs, b.UsualErrorPct, b.NowMs, b.NowErrorPct, b.SharePct, b.Callers, b.Worse)
		}
		kind, size := "", 0
		if r.CoGroup != nil {
			kind, size = r.CoGroup.Kind, r.CoGroup.Size
		}
		fmt.Fprintf(&b, "  行：%s %s %s 起，%s %d 起，挂在下面 %d 起\n", r.Subject, r.Severity, spanText(r.StartedAt.Sub(broke)), kind, size, r.LinkedCount)
	}
	for _, l := range s.told {
		fmt.Fprintf(&b, "  %s 通知：%s\n", spanText(l.at.Sub(broke)), strings.ReplaceAll(fmt.Sprint(l.detail), "\n", "\n      "))
	}
	fmt.Fprintf(&b, "  调查：%s\n", strings.Join(s.studied, "、"))
	return b.String() + b2.String()
}

// oneCauseCase 一个例子与该看到的
type oneCauseCase struct {
	name  string
	world func(w *sceneWorld)
	play  func(p *detectionPlay)
	// rows 事件列表最多几行；told 最多几条通知（含好了的那条）；studied 最多自动深入调查几起。都为 0 = 不看
	rows, told, studied int
	// kind 合成的那一行算哪一种；head 那一行是谁（对象的名字）；空 = 不看
	kind, head string
	// blamed 那一行（只有一行时是第一行）写成哪个数据库、外部地址带的；"-" = 不许写是谁带的
	blamed string
	// inside 至少合进去几起
	inside int
	// apart 反例：这几个各是各的，任何两个都不在一件里
	apart []string
	check func(t *testing.T, p *detectionPlay, s oneCauseSeen)
}

func TestOneCause(t *testing.T) {
	if withoutRace.Rerun(t, "TestOneCause") {
		return
	}
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	defer debug.SetGCPercent(debug.SetGCPercent(400)) // 每一轮都在编解码快照，垃圾多、活的少
	t.Run("例子", func(t *testing.T) {                  // 并着放；外面这一层等全部放完，才把时区换回去
		for _, c := range slices.Concat(sameMinuteCases, entryCases, dependencyCases, sharedCases) {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				var s oneCauseSeen
				out := playDetection(t, detectionScenario{name: "一个原因：" + c.name, group: groupTogether, usual: shortUsual, world: c.world, play: func(p *detectionPlay) {
					c.play(p)
					s = p.seen()
					if c.check != nil {
						c.check(t, p, s)
					}
				}})
				t.Log("\n" + s.describe(out.broke))
				c.judge(t, s, out)
			})
		}
	})
}

func (c oneCauseCase) judge(t *testing.T, s oneCauseSeen, out detectionOutcome) {
	t.Helper()
	for _, n := range []struct {
		what      string
		got, most int
	}{{"事件列表的行数", len(s.rows), c.rows}, {"通知条数", len(s.told), c.told}, {"自动深入调查了几起", len(s.studied), c.studied}} {
		if n.most > 0 && n.got > n.most {
			t.Errorf("%s %d，最多该 %d", n.what, n.got, n.most)
		}
	}
	if c.kind != "" {
		i := slices.IndexFunc(s.rows, func(r *aiops.Incident) bool { return r.CoGroup != nil && r.CoGroup.Kind == c.kind })
		if i < 0 {
			t.Errorf("没有合成「%s」的那一行", c.kind)
		} else if r := s.rows[i]; r.CoGroup.Size < c.inside || c.head != "" && nameOf(r.Subject) != c.head {
			t.Errorf("合成的那一行是 %s、%d 起，该是 %s、至少 %d 起", r.Subject, r.CoGroup.Size, cmp.Or(c.head, "随便谁"), c.inside)
		}
	}
	for _, r := range s.rows {
		switch got := r.Blamed; {
		case c.blamed == "-" && got != nil:
			t.Errorf("%s 写成 %s 带的", r.Subject, got.Key())
		case c.blamed != "" && c.blamed != "-" && len(s.rows) == 1 && (got == nil || got.Name != c.blamed):
			t.Errorf("%s 该写成 %s 带的：%+v", r.Subject, c.blamed, got)
		}
	}
	for i, a := range c.apart {
		for _, b := range c.apart[i+1:] {
			if out.together(a, b) {
				t.Errorf("%s 与 %s 是两件事，却合成了一件", a, b)
			}
		}
	}
	if len(c.apart) > 0 {
		for _, name := range c.apart {
			if !slices.ContainsFunc(slices.Concat(out.early, out.incidents), func(inc *openedIncident) bool { return nameOf(inc.subject) == name }) {
				t.Errorf("反例里 %s 没开事件，说明不了什么", name)
			}
		}
	}
}

// together 两个对象的事件有没有连在一起（归到同一个源头、或同一组）
func (out detectionOutcome) together(a, b string) bool {
	all := slices.Concat(out.early, out.incidents)
	for _, x := range all {
		for _, y := range all {
			if nameOf(x.subject) == a && nameOf(y.subject) == b && out.parties[x.id] == out.parties[y.id] {
				return true
			}
		}
	}
	return false
}

// outsideGone 集群到外面断了 lasts：隧道组件没就绪，要连外面数据库的三个先后没就绪，入口全都打不开
func (p *detectionPlay) outsideGone(lasts time.Duration) {
	p.drops("tunnel", p.broke, lasts)
	for i, name := range outsiders {
		p.drops(name, p.broke.Add(time.Duration(10*(i+1))*time.Second), lasts)
	}
	p.w.cutOff = during(p.broke, lasts, 0, 1)
}

var sameMinuteCases = []oneCauseCase{
	{
		name: "集群到外面断了四分钟：隧道、三个工作负载、十七个入口", world: edgeWorld(17),
		rows: 1, told: 3, studied: 1, kind: "together", inside: 21,
		play: func(p *detectionPlay) {
			p.outsideGone(4 * time.Minute)
			p.live(4 * time.Minute)
			p.healed = time.Now()
			p.live(30 * time.Minute)
		},
	},
	{
		name: "故障链把一起坏的几处并排画出来，不挑一个写成源头", world: edgeWorld(12),
		play: func(p *detectionPlay) {
			p.outsideGone(25 * time.Minute)
			p.live(20 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			roles := p.spreadOf(s.rows[0].ID)
			for _, name := range append(slices.Clone(outsiders), "tunnel") { // 别的几起写的是它们坏的那个 Pod
				if !slices.ContainsFunc(slices.Collect(maps.Keys(roles)), func(row string) bool {
					return strings.HasPrefix(row, name) && roles[row] == model.SpreadTogether
				}) {
					t.Errorf("%s 没写成一起坏的：%v", name, roles)
				}
			}
			for name, role := range roles {
				if role == model.SpreadSource {
					t.Errorf("把 %s 写成了源头", name)
				}
			}
		},
	},
	{
		name: "同样的事断了二十五分钟，声明过隧道", world: edgeWorld(17),
		rows: 1, told: 4, studied: 1, kind: "together", inside: 21, // 半小时还没好的照旧提醒一次
		play: func(p *detectionPlay) {
			p.declareTunnel()
			p.outsideGone(25 * time.Minute)
			p.live(25 * time.Minute)
			p.healed = time.Now()
			p.live(35 * time.Minute)
		},
	},
	{
		name: "断着的时候主控重启：还是一件，不重发", world: edgeWorld(17),
		rows: 1, told: 4, studied: 1, kind: "together", inside: 21,
		play: func(p *detectionPlay) {
			p.outsideGone(25 * time.Minute)
			p.live(12 * time.Minute)
			p.masterDown(time.Minute)
			p.live(12 * time.Minute)
			p.healed = time.Now()
			p.live(35 * time.Minute)
		},
	},
	{
		name: "三小时后又断了一次：两次各是一件", world: edgeWorld(8),
		rows: 2, told: 6, studied: 1, kind: "together", inside: 12,
		play: func(p *detectionPlay) {
			p.outsideGone(8 * time.Minute)
			p.live(20 * time.Minute)
			p.steady(160 * time.Minute)
			again := time.Now()
			for i, name := range append([]string{"tunnel"}, outsiders...) {
				p.drops(name, again.Add(time.Duration(10*i)*time.Second), 8*time.Minute)
			}
			p.w.cutOff = during(again, 8*time.Minute, 0, 1)
			p.live(8 * time.Minute)
			p.healed = time.Now()
			p.live(30 * time.Minute)
		},
	},
	{
		name: "合过一件的里头，三小时后只有一个又坏了：只说它", world: edgeWorld(8),
		play: func(p *detectionPlay) {
			p.outsideGone(8 * time.Minute)
			p.live(20 * time.Minute)
			p.steady(160 * time.Minute)
			p.drops("contacts", time.Now(), 25*time.Minute)
			p.live(25 * time.Minute)
			p.healed = time.Now()
			p.live(30 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			for _, l := range s.told {
				if text := fmt.Sprint(l.detail); l.at.Sub(p.broke) > 2*time.Hour && (!strings.Contains(text, "crm/contacts") || strings.Contains(text, "同一分钟一起坏")) {
					t.Errorf("%s 说的不只是它：%s", spanText(l.at.Sub(p.broke)), text)
				}
			}
			if last := s.told[len(s.told)-1]; last.at.Sub(p.broke) < 2*time.Hour {
				t.Error("它又坏了二十五分钟，一条都没说")
			}
		},
	},
	{
		name: "网关一个接口报错：网关、它的入口、全集群的错误日志是一件",
		rows: 1, told: 2, studied: 1,
		play: func(p *detectionPlay) {
			a := p.w.app("front")
			a.fails, a.logErrors = during(p.broke, 20*time.Minute, 0.002, 0.25), during(p.broke, 20*time.Minute, 0, 2)
			p.live(20 * time.Minute)
			p.healed = time.Now()
			p.live(35 * time.Minute)
		},
	},
	{
		name: "合成一件之后，有一个没跟着好", world: edgeWorld(5),
		rows: 1, told: 4, studied: 1, kind: "together", inside: 9,
		play: func(p *detectionPlay) {
			p.outsideGone(8 * time.Minute)
			p.drops("contacts", p.broke, 80*time.Minute)
			p.live(80 * time.Minute)
			p.healed = time.Now()
			p.live(20 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			if !slices.ContainsFunc(s.told, func(l flowLine) bool {
				return strings.Contains(fmt.Sprint(l.detail), "contacts 没就绪，还没好，已经")
			}) {
				t.Error("别的都好了、只剩 contacts 没好，没有说")
			}
		},
	},
	{
		name: "二十秒里同一个命名空间七个工作负载起不来，没有发布", world: func(w *sceneWorld) {
			for i := range 7 {
				w.add(&sceneApp{ns: "stack", name: fmt.Sprintf("worker-%d", i+1), want: 1, rps: 0.2, medianMs: 40})
			}
		},
		rows: 1, told: 3, studied: 1, kind: "together", inside: 7,
		play: func(p *detectionPlay) {
			for i := range 7 {
				p.drops(fmt.Sprintf("worker-%d", i+1), p.broke.Add(time.Duration(3*i)*time.Second), 25*time.Minute)
			}
			p.live(25 * time.Minute)
			p.healed = time.Now()
			p.live(35 * time.Minute)
		},
	},
	{
		name: "两件不相干的事前后脚发生", world: edgeWorld(2), apart: []string{"billing", "cart"},
		play: func(p *detectionPlay) {
			p.drops("billing", p.broke, 20*time.Minute)
			p.drops("cart", p.broke.Add(40*time.Second), 20*time.Minute)
			p.live(20 * time.Minute)
			p.healed = time.Now()
			p.live(20 * time.Minute)
		},
	},
	{
		name: "三个服务各自因为自己的发布变慢", world: edgeWorld(1), apart: []string{"catalog", "billing", "gallery"},
		play: func(p *detectionPlay) {
			for i, name := range []string{"catalog", "billing", "gallery"} {
				a := p.w.app(name)
				p.waitUntil(p.broke.Add(time.Duration(i) * 40 * time.Second))
				a.release(time.Now(), nil)
				a.slower, a.rate = steps(p.broke.Add(3*time.Minute), 1, 6), steps(p.broke, 1, 3)
			}
			p.live(35 * time.Minute)
			p.heal()
			p.live(20 * time.Minute)
		},
	},
	{
		name: "平时就一起抖的几个又一起抖了", world: edgeWorld(1), apart: outsiders,
		play: func(p *detectionPlay) {
			for round := range 7 { // 每一个半小时抖一次，前六次各在各的时刻
				for i, name := range outsiders {
					at := time.Now().Add(time.Duration(i*9) * time.Minute)
					if round == 6 {
						at = time.Now().Add(time.Duration(i*10) * time.Second)
					}
					p.drops(name, at, 7*time.Minute)
				}
				if round == 6 {
					p.broke = time.Now()
				}
				p.live(90 * time.Minute)
			}
			p.healed = time.Now()
		},
	},
}

// waitUntil 照 10 秒一份放到这一刻
func (p *detectionPlay) waitUntil(at time.Time) {
	if d := time.Until(at); d > 0 {
		p.live(d)
	}
}

var entryCases = []oneCauseCase{
	{
		name: "隧道组件断了，几个入口从外面打不开", world: edgeWorld(5),
		rows: 1, told: 3, studied: 1, kind: "entry", head: "tunnel", inside: 6,
		play: func(p *detectionPlay) {
			p.declareTunnel()
			p.drops("tunnel", p.broke, 20*time.Minute)
			p.w.cutOff = during(p.broke, 20*time.Minute, 0, 1)
			p.live(20 * time.Minute)
			p.healed = time.Now()
			p.live(35 * time.Minute)
		},
	},
	{
		name: "故障链由隧道组件带着各入口", world: edgeWorld(5),
		play: func(p *detectionPlay) {
			p.declareTunnel()
			p.drops("tunnel", p.broke, 20*time.Minute)
			p.w.cutOff = during(p.broke, 20*time.Minute, 0, 1)
			p.live(12 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			head := s.rows[0]
			entry := head.CoGroup.Members[slices.IndexFunc(head.CoGroup.Members, func(m aiops.IncidentLinkRef) bool { return m.IncidentID != head.ID })]
			for _, id := range []string{head.ID, entry.IncidentID} { // 从组件、从其中一个入口看，源头都是组件
				roles, dragged := p.spreadOf(id), 0
				for name, role := range roles {
					if (role == model.SpreadSource) != strings.HasPrefix(name, "tunnel") {
						t.Errorf("从 %s 看，%s 写成 %q", id, name, role)
					}
					if role == model.SpreadDragged {
						dragged++
					}
				}
				if dragged == 0 {
					t.Errorf("从 %s 看不到跟着坏的入口：%v", id, roles)
				}
			}
		},
	},
	{
		name: "入口先打不开，隧道组件过一会儿才没就绪", world: edgeWorld(5),
		rows: 1, told: 3, studied: 2, // 入口那一组等满两分钟就开始查了，那时候还不知道组件坏了
		kind: "entry", head: "tunnel", inside: 6,
		play: func(p *detectionPlay) {
			p.declareTunnel()
			p.w.cutOff = during(p.broke, 20*time.Minute, 0, 1)
			p.drops("tunnel", p.broke.Add(90*time.Second), 19*time.Minute)
			p.live(20 * time.Minute)
			p.healed = time.Now()
			p.live(35 * time.Minute)
		},
	},
	{
		name: "隧道组件断了一个副本，只有一个入口打不开", world: edgeWorld(5), apart: []string{"tunnel", "site-02"},
		play: func(p *detectionPlay) {
			p.declareTunnel()
			p.drops("tunnel", p.broke, 20*time.Minute)
			p.w.app("site-02").fails = during(p.broke, 20*time.Minute, 0.002, 1)
			p.live(20 * time.Minute)
			p.healed = time.Now()
			p.live(20 * time.Minute)
		},
	},
}
