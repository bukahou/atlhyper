package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/service/query"
)

// 20001 号起的剧本怎么放，与放的时候记下什么

// claimTruth 放的时候记下的：几个时刻事件列表什么样；每次发布背后的服务各在什么时候说了什么
type claimTruth struct {
	looks    []claimLook
	releases map[string]*saidRelease
}

type claimLook struct {
	at   time.Time
	rows []*aiops.Incident
}

// saidRelease 一次发布背后的一个服务
type saidRelease struct {
	app  string
	at   time.Time
	said []releaseWord // 说法变过的每一次
}

type releaseWord struct {
	at      time.Time
	outcome model.ReleaseOutcome
	text    string
}

// watchScene 留着各段请求的集群，照 NewMaster 接上「每次发布之后有没有变差」
func watchScene(probed probes.CommandRunner, m *flowMaster, rec *changes.ChangeRecorder) *releasecompare.Watcher {
	w, ok := probed.(*sceneWorld)
	if !ok || !w.ships {
		return nil
	}
	svc := query.NewQueryService(query.QueryServiceDeps{Store: m.store, AIOpsEngine: m.engine, ChangeEventRepo: m.db.ChangeEvents, AdminRepos: query.AdminRepos{Command: m.db.Command}})
	rec.WithReleaseBaselines(releasecompare.NewReleaseBaselines(svc, svc))
	return releasecompare.NewReleaseWatcher(releasecompare.WatchDeps{Releases: m.db.ChangeEvents, Clusters: m.store, APM: w, Hours: w})
}

// buildClaims 外面的几处、晚到、时钟不对的节点；要看发布之后的留着各段请求
func (r *randomPlay) buildClaims(w *sceneWorld) {
	if r.plan.seed <= lastMoreSeed {
		return
	}
	w.lateBy, w.lateRng = r.plan.lag, rand.New(rand.NewPCG(r.plan.seed, 18))
	if r.plan.offNode != "" {
		w.node(r.plan.offNode).skew = r.plan.offBy
	}
	if w.ships = r.plan.theme == themeShips; w.ships || r.plan.theme == themeBlind {
		w.archive = map[string][]archivedSlot{}
	}
	r.places = map[string]*sceneDependency{}
	for _, dep := range r.plan.deps {
		place := &sceneDependency{system: dep.system, name: dep.name, host: dep.host, address: dep.address}
		place.slower = func(now time.Time) float64 {
			times := 1.0
			for _, e := range r.events {
				if e.dep == dep.key && e.is(faultDepSlow, calmDepSlow) {
					times *= 1 + (e.amount-1)*e.level(now)
				}
			}
			return times
		}
		place.fails = func(now time.Time) (bad float64) {
			for _, e := range r.events {
				if e.dep == dep.key && e.is(faultDepFails) {
					bad += e.amount * e.level(now)
				}
			}
			return min(bad, 1)
		}
		r.places[dep.key] = place
	}
}

// driveClaims 用哪几处、平时就晃的、新版本差的那几样
func (r *randomPlay) driveClaims(w *sceneWorld, app *sceneApp, a *randomApp) {
	if r.plan.seed <= lastMoreSeed {
		return
	}
	on := func(kind string, now time.Time, of func(e *liveEvent) float64) (sum float64) {
		for _, e := range r.events {
			if e.is(kind) && e.target == a.name {
				sum += of(e) * e.level(now)
			}
		}
		return sum
	}
	for _, u := range a.uses {
		use := &sceneUse{on: r.places[u.dep], per: u.per, ms: u.ms, address: u.address}
		mine := func(e *liveEvent) bool { return e.dep == u.dep }
		more := func(kind string) change {
			return func(now time.Time) float64 {
				return 1 + on(kind, now, func(e *liveEvent) float64 {
					if !mine(e) {
						return 0
					}
					return e.amount - 1
				})
			}
		}
		use.own, use.more = more(faultOwnQuery), more(faultMoreCalls)
		use.pool = func(now time.Time) float64 {
			return on(faultPool, now, func(e *liveEvent) float64 {
				if !mine(e) {
					return 0
				}
				return e.amount
			})
		}
		app.uses = append(app.uses, use)
	}
	if a.jitter > 0 { // 几条长短不一的波叠起来，每天都这样
		slower, phase := app.slower, float64(len(a.name))+a.medianMs
		app.slower = func(now time.Time) float64 {
			t := now.Sub(w.born).Minutes()
			wave := math.Sin(2*math.Pi*t/23+phase) + math.Sin(2*math.Pi*t/9.7+2*phase) + math.Sin(2*math.Pi*t/41+3*phase)
			return slower.at(now, 1) * math.Exp(a.jitter*wave/2)
		}
	}
	fails, rate := app.fails, app.rate
	app.fails = func(now time.Time) float64 {
		share, bad := w.newerIfAny(app, now)
		return min(fails.at(now, app.failing)+share*bad.fails, 1)
	}
	app.rate = func(now time.Time) float64 {
		if share, bad := w.newerIfAny(app, now); bad.silent {
			return rate.at(now, 1) * (1 - share)
		}
		return rate.at(now, 1)
	}
}

func (w *sceneWorld) newerIfAny(a *sceneApp, now time.Time) (float64, newerWorse) {
	if len(a.worseRevs) == 0 {
		return 0, newerWorse{}
	}
	return w.newerAt(a, now)
}

// claimTruth 真相里另外算上的：外面那一处拖慢了多少、新版本换了几成
func (w *sceneWorld) claimTruth(a *sceneApp, now time.Time, s *truthSample) {
	waiting := 0.0
	for _, u := range a.uses {
		waiting += u.waiting(now)
	}
	if waiting > 0 {
		s.slower *= 1 + waiting/(a.medianMs*math.Exp(1.645*a.spread)*s.slower) // 多等的是加上去的：按 P95 折成倍数
	}
	share, bad := w.newerIfAny(a, now)
	if s.newer = share; share >= opMatters && bad.slower > 1 {
		s.slower *= bad.slower
	}
}

// arrangeClaims 20001 号起才有的几种事，到点了动哪里
func (r *randomPlay) arrangeClaims(e *liveEvent, app *sceneApp) {
	begin, w := func(do func()) { r.at(e.from, do) }, r.w
	end := func(do func()) { r.at(e.to, do) }
	switch e.kind {
	case faultSpread:
		for i, name := range e.own(r.truth) {
			at := e.from.Add(e.offsets[i])
			begin(func() {
				r.find(name).everyPod(func(before podLife) podLife { return notReadyFor(at, e.to.Add(-e.lags[i]).Sub(at), before) })
			})
		}
	case faultNewWorse, faultNewSilent, calmPart:
		begin(func() {
			app.release(e.from, nil)
			if e.hold > 0 {
				app.holdPods, app.holdUntil = e.hold, e.from.Add(e.holds)
			}
			if e.is(calmPart) {
				return
			}
			if app.worseRevs == nil {
				app.worseRevs = map[int]newerWorse{}
			}
			bad := newerWorse{silent: e.is(faultNewSilent)}
			switch e.reason {
			case "变慢":
				bad.slower = e.amount
			case "报错":
				bad.fails = e.amount
			}
			app.worseRevs[app.rev] = bad
		})
		switch {
		case e.is(calmPart) || e.fix == "下一版修好":
		case e.fix == "退回":
			end(func() { app.rollback(e.to) })
		default:
			end(func() { app.release(e.to, nil) })
		}
	case gapNode:
		begin(func() { w.node(e.target).blind = true })
		end(func() { w.node(e.target).blind = false })
	case gapWrites:
		begin(w.writeStops)
		end(w.writeResumes)
	case gapStation: // 它带着采集器与库：这一段的链路没人收，快照、心跳都没有，指令没人答
		begin(func() {
			r.c.silent, w.awayFrom, w.awayTo = true, e.from, e.to
			w.setOffline(true)
			w.setGap(false, true)
		})
		end(func() {
			r.c.silent, r.c.run, r.c.seq, w.justStarted = false, r.c.run+"+", 0, true
			w.setOffline(false)
			w.setGap(false, false)
		})
	case gapDrops:
		begin(func() { w.sampled = during(e.from, e.lasts, 1, 1-e.amount) })
		end(func() { w.sampled = nil })
	}
}

// lookAround 出事一刻钟之后、修好之前，各看一眼事件列表
func (r *randomPlay) lookAround(e *liveEvent) {
	if r.plan.seed <= lastMoreSeed || !e.fault() {
		return
	}
	until := e.until(r.truth)
	for _, at := range []time.Time{e.from.Add(15 * time.Minute), e.from.Add(25 * time.Minute), until.Add(-10 * time.Second)} {
		if at.Before(until) && at.Sub(e.from) > 5*time.Minute {
			r.at(at, r.look)
		}
	}
}

func (r *randomPlay) look() {
	now := time.Now()
	if n := len(r.truth.looks); n > 0 && r.truth.looks[n-1].at.Equal(now) {
		return
	}
	rows, _, err := r.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: r.c.id, From: r.broke.Add(-2 * time.Hour), Grouped: true, Expected: aiops.ExpectedExclude, Limit: 300})
	r.must(err)
	r.truth.looks = append(r.truth.looks, claimLook{now, rows})
}

// lookAtReleases 每分钟看一遍发布之后怎么样（与主控的定时任务同一段），记下说法变了的
func (r *randomPlay) lookAtReleases(now time.Time) {
	if r.releases == nil || now.Second() != 10 {
		return
	}
	ctx := context.Background()
	r.releases.CheckReleases(ctx)
	rows, err := r.db.ChangeEvents.List(ctx, database.ChangeEventQuery{ClusterID: r.c.id, Since: r.broke.Add(-time.Hour), Kinds: []string{changes.KindRollout}, Limit: 500})
	r.must(err)
	if r.truth.releases == nil {
		r.truth.releases = map[string]*saidRelease{}
	}
	for _, row := range rows {
		item := model.ChangeItem{ID: row.ID, At: database.Stamp(row.At), Kind: row.Kind, Entity: model.ChangeEntity{Key: row.EntityKey}, Detail: json.RawMessage(row.Detail)}
		if row.ReleaseCheck != "" {
			item.Check = &model.ReleaseCheck{}
			r.must(json.Unmarshal([]byte(row.ReleaseCheck), item.Check))
		}
		for _, o := range releasecompare.OutcomesOf(item, now) {
			key := row.ID + " " + o.Name
			one := r.truth.releases[key]
			if one == nil {
				one = &saidRelease{app: o.Name, at: row.At}
				r.truth.releases[key] = one
			}
			if n := len(one.said); n == 0 || one.said[n-1].outcome.State != o.State {
				one.said = append(one.said, releaseWord{now, o, releasecompare.DescribeOutcome(o)})
			}
		}
	}
}
