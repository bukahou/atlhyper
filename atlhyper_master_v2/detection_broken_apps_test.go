package atlhyper_master_v2

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
)

// 照真的弄坏过的几次放一遍：从弄坏到查完、告诉人

// threeSmallApps 三个小应用：stock 是共用的下游，basket 与 checkout 都只调它；各一个副本，内存上限 96Mi
func threeSmallApps(w *sceneWorld) {
	w.apps = nil
	small := map[int]string{0: "96Mi", 1: "96Mi"}
	w.add(&sceneApp{ns: "mall", name: "stock", want: 1, rps: 6, swing: 0.1, medianMs: 8, limits: small})
	for _, name := range []string{"basket", "checkout"} {
		w.add(&sceneApp{ns: "mall", name: name, want: 1, rps: 3, swing: 0.1, medianMs: 12, calls: map[string]float64{"stock": 1}, limits: small})
	}
}

// exitsAtStart 新版本一起来就退出：读配置出错，从来没就绪过
func exitsAtStart(created time.Time) podLife {
	return dies(created.Add(4*time.Second), time.Second, 0, "Error", startsIn(created, 24*time.Hour))
}

// brokenRun 放完之后留下的：每一条变化、每一份调查
type brokenRun struct {
	broke   time.Time
	lines   []flowLine
	reports map[string][]*database.AIReport // 主体 → 调查
}

// after 弄坏之后某一种记录，按先后
func (r brokenRun) after(what string) (out []flowLine) {
	for _, l := range r.lines {
		if l.what == what && !l.at.Before(r.broke) {
			out = append(out, l)
		}
	}
	return out
}

// investigated 这个主体查过几次：初步看法、深入调查
func (r brokenRun) investigated(subject string) (quick, deep int) {
	for _, one := range r.reports[subject] {
		if one.Role == aiops.InvestigationRoleBackground {
			quick++
		} else {
			deep++
		}
	}
	return quick, deep
}

func playBroken(t *testing.T, name string, sure float64, play func(p *detectionPlay)) (run brokenRun) {
	t.Helper()
	playDetection(t, detectionScenario{name: name, group: groupFault, usual: shortUsual, world: threeSmallApps, play: func(p *detectionPlay) {
		for _, subject := range []string{"mall/deployment/checkout", "mall/service/stock@prod"} {
			p.script[subject] = flowInvestigation{takes: 26 * time.Second, sure: sure}
		}
		play(p)
		p.mu.Lock()
		defer p.mu.Unlock()
		run = brokenRun{broke: p.broke, lines: p.lines, reports: map[string][]*database.AIReport{}}
		for id, subject := range p.subjects {
			reports, err := p.db.AIReport.ListByIncident(p.t.Context(), id)
			p.must(err)
			run.reports[subject] = append(run.reports[subject], reports...)
		}
	}})
	for _, l := range run.lines {
		if !l.at.Before(run.broke) && (l.what == "notify" || strings.HasPrefix(l.what, "transition") || strings.HasPrefix(l.what, "investigate")) {
			t.Logf("%s %s %s %s", spanText(l.at.Sub(run.broke)), l.subject, l.what, strings.SplitN(fmt.Sprint(l.detail), "\n", 2)[0])
		}
	}
	return run
}

// releaseThatWontStart 发一个起不来的版本，旧的一直在接请求
func releaseThatWontStart(p *detectionPlay) {
	p.w.app("checkout").release(p.broke, exitsAtStart)
	p.live(12 * time.Minute)
}

// sharedFails 共用的下游换成六成请求出错的版本，一刻钟后换回来
func sharedFails(p *detectionPlay) {
	stock, since := p.w.app("stock"), p.broke.Add(20*time.Second)
	stock.release(p.broke, nil)
	stock.fails, stock.logErrors = steps(since, 0.002, 0.6), steps(since, 0, 3.6)
	p.live(10 * time.Minute)
	p.heal()
	p.live(20 * time.Minute)
}

// 这一轮已经查出过结论、之后没有新的情况：升档、升级都不再从头查一遍，初步看法也不再做。把握高不高都一样
func TestBrokenApps_InvestigatedOnce(t *testing.T) {
	t.Parallel()
	for _, sure := range []float64{0.9, 0.6} {
		for name, c := range map[string]struct {
			subject string
			play    func(p *detectionPlay)
		}{
			"新版本起不来，旧的在接": {"mall/deployment/checkout", releaseThatWontStart},
			"共用的下游报错":     {"mall/service/stock@prod", sharedFails},
		} {
			t.Run(fmt.Sprintf("%s，把握 %g", name, sure), func(t *testing.T) {
				t.Parallel()
				run := playBroken(t, name, sure, c.play)
				if quick, deep := run.investigated(c.subject); quick != 1 || deep != 1 {
					t.Errorf("初步看法 %d 次、深入调查 %d 次，各应一次", quick, deep)
				}
			})
		}
	}
}

// 坏了六成的，从开起来的那一刻起就说六成：前面几分钟还没坏的请求不算进去
func TestBrokenApps_FailingShare(t *testing.T) {
	t.Parallel()
	run := playBroken(t, "共用的下游报错，说几成", 0.6, sharedFails)
	seen := 0
	for _, l := range run.lines {
		tr, ok := l.detail.(aiops.IncidentTransition)
		if !ok || l.at.Before(run.broke) || tr.SubjectKey != "mall/service/stock@prod" || tr.Problem == nil || tr.Kind == aiops.TransitionRecoveryStarted {
			continue
		}
		now := 0.0
		switch {
		case tr.Problem.Usual != nil && tr.Problem.Usual.Now != nil:
			now = *tr.Problem.Usual.Now
		case tr.Problem.Level != nil:
			now = tr.Problem.Level.Now
		}
		seen++
		if now < 52 || now > 68 { // 几百个请求，碰巧差几个点
			t.Errorf("%s 说有 %.1f%% 的请求失败，真的是六成", spanText(l.at.Sub(run.broke)), now)
		}
	}
	if seen < 2 {
		t.Errorf("开起来、升级时都该说得出几成（只有 %d 次）", seen)
	}
}

// 新版本起不来、旧的一直在接请求：停在「中」，标题说得出是新版本；没到深入调查的门槛（高）也照样查，不等升级
func TestBrokenApps_NewVersionWontStart(t *testing.T) {
	t.Parallel()
	run := playBroken(t, "新版本起不来，说清楚", 0.9, func(p *detectionPlay) {
		now := time.Now().UTC()
		p.must(p.db.AIRoleBudget.Upsert(p.t.Context(), &database.AIRoleBudget{Role: "analysis", AutoTriggerMinSeverity: "high", AutoTriggerMode: "auto", DailyResetAt: &now, MonthlyResetAt: &now}))
		releaseThatWontStart(p)
	})
	for _, l := range run.lines {
		if tr, ok := l.detail.(aiops.IncidentTransition); ok && !l.at.Before(run.broke) && severity.Rank(tr.Severity) > severity.Rank(severity.Medium) {
			t.Errorf("%s 严重度到了 %s：旧版本还在接请求，没影响到人", spanText(l.at.Sub(run.broke)), tr.Severity)
		}
	}
	told := run.after("notify")
	if len(told) != 1 || !strings.Contains(fmt.Sprint(told[0].detail), "中 · Deployment mall/checkout · 新版本起不来，旧版本还在接请求；容器") {
		t.Errorf("应发一条，说清是新版本起不来：%d 条", len(told))
	}
	if looked := run.after("investigate atlhyper.incident_analysis"); len(looked) != 1 || looked[0].at.Sub(run.broke) > 5*time.Minute {
		t.Errorf("该自动查一次，不等升级：%d 次", len(looked))
	}
}

// 旧的那几个也不够了、或请求真的变差了：照原来的升
func TestBrokenApps_NewVersionWontStart_HurtsPeople(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ worse func(p *detectionPlay) }{
		"旧的也断了": {func(p *detectionPlay) {
			p.w.app("checkout").everyPod(func(before podLife) podLife { return losesReady(p.broke.Add(30*time.Second), before) })
		}},
		"旧的还在，可是它的请求在失败": {func(p *detectionPlay) { p.w.app("checkout").fails = steps(p.broke.Add(30*time.Second), 0.002, 0.4) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := playBroken(t, "新版本起不来，"+name, 0.9, func(p *detectionPlay) {
				c.worse(p)
				releaseThatWontStart(p)
			})
			worst := ""
			for _, l := range run.lines {
				if tr, ok := l.detail.(aiops.IncidentTransition); ok && tr.SubjectKey == "mall/deployment/checkout" && severity.Rank(tr.Severity) > severity.Rank(worst) {
					worst = tr.Severity
				}
			}
			if severity.Rank(worst) < severity.Rank(severity.High) {
				t.Errorf("最重只到 %s", worst)
			}
		})
	}
}

// 没有配接收人：共用的坏了，发送记录里只有它一条，跟着坏的两个与全集群的错误日志不各记一条
func TestBrokenApps_NoReceiver(t *testing.T) {
	t.Parallel()
	var records []*database.NotifyDelivery
	playBroken(t, "共用的下游报错，没有接收人", 0.9, func(p *detectionPlay) {
		receivers, err := p.db.NotifyReceiver.List(p.t.Context())
		p.must(err)
		for _, r := range receivers {
			p.must(p.db.NotifyReceiver.Delete(p.t.Context(), r.ID))
		}
		p.remembered.receivers.forget()
		sharedFails(p)
		records, err = p.db.NotifyDelivery.List(p.t.Context(), database.NotifyDeliveryQueryOpts{Limit: 100})
		p.must(err)
	})
	var got []string
	for _, r := range records {
		got = append(got, r.AlertTitle+" "+r.Kind+" "+r.Status)
	}
	if len(got) != 1 || !strings.Contains(got[0], "mall/stock") {
		t.Errorf("应只有源头一条：%q", got)
	}
}

// 「高」以上的开起来就告诉人：共用的坏了两分半就说，跟着坏的几个同一刻开、归属晚几秒定，也只说源头一条；升级时不再说；好了发一条
func TestBrokenApps_ToldAtOnce(t *testing.T) {
	t.Parallel()
	run := playBroken(t, "共用的下游报错，开起来就说", 0.9, sharedFails)
	told := run.after("notify")
	if len(told) != 2 || !strings.Contains(fmt.Sprint(told[0].detail), "服务 mall/stock") || !strings.Contains(fmt.Sprint(told[1].detail), "好了 · 服务 mall/stock") {
		t.Fatalf("应只有源头的两条（坏了、好了），有 %d 条", len(told))
	}
	if at := told[0].at.Sub(run.broke); at > 4*time.Minute {
		t.Errorf("坏了 %s 才告诉人", spanText(at))
	}
}

// 说过之后没到升级就好了的：也说一声好了
func TestBrokenApps_ToldThenFine(t *testing.T) {
	t.Parallel()
	run := playBroken(t, "坏四分钟就好", 0.9, func(p *detectionPlay) {
		stock := p.w.app("stock")
		stock.fails = during(p.broke, 4*time.Minute, 0.002, 0.6)
		stock.logErrors = during(p.broke, 4*time.Minute, 0, 3.6)
		p.live(25 * time.Minute)
	})
	for _, l := range run.lines {
		if tr, ok := l.detail.(aiops.IncidentTransition); ok && tr.Kind == aiops.TransitionEscalated && !l.at.Before(run.broke) {
			t.Errorf("四分钟就好了，不该升级：%s", tr.SubjectKey)
		}
	}
	told := run.after("notify")
	if len(told) != 2 || !strings.Contains(fmt.Sprint(told[1].detail), "好了 · 服务 mall/stock") {
		t.Errorf("坏了、好了各一条，有 %d 条", len(told))
	}
}
