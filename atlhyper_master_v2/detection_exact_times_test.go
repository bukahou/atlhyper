package atlhyper_master_v2

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query"
)

// exactCase 一起真的从 broke 坏到 broke + lasts 的服务故障
type exactCase struct {
	name  string
	app   string
	lasts time.Duration
	bad   func(a *sceneApp, at time.Time)
	// toldWithin 从坏起最晚多久告诉人；0 = 自己就好了，不用告诉
	toldWithin time.Duration
}

var totalText = regexp.MustCompile(`一共坏了 (?:(\d+) 小时 ?)?(?:(\d+) 分钟)?`)

// 几点开始坏、几点好、坏了多久准到一两分钟，好了十来分钟就写成恢复；事件列表、详情、故障链源头那一行、来龙去脉、通知说的是同一个数
func TestExactTimes_SameEverywhere(t *testing.T) {
	failing := func(share float64) func(a *sceneApp, at time.Time) {
		return func(a *sceneApp, at time.Time) { a.fails = steps(at, a.failing, share) }
	}
	slower := func(times float64) func(a *sceneApp, at time.Time) {
		return func(a *sceneApp, at time.Time) { a.slower = steps(at, 1, times) }
	}
	for _, c := range []exactCase{
		{"网关三成请求失败，十分钟", "front", 10 * time.Minute, failing(0.3), 9 * time.Minute},
		{"登录慢了三倍，二十七分钟", "checkout", 27 * time.Minute, slower(3), 14 * time.Minute},
		{"首页推荐慢了一倍，两小时四十二分", "catalog", 162 * time.Minute, slower(2), 14 * time.Minute},
		{"六成请求失败，四分钟就好了", "checkout", 4 * time.Minute, failing(0.6), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var list, detail *aiops.Incident
			var full *aiops.IncidentDetail
			var chained *model.IncidentChain
			out := playDetection(t, detectionScenario{name: "时刻：" + c.name, group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
				c.bad(p.w.app(c.app), p.broke)
				p.live(c.lasts)
				p.heal()
				p.live(20 * time.Minute)
				ctx := context.Background()
				all, _, err := p.engine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "east", Limit: 20})
				p.must(err)
				for _, inc := range all {
					if nameOf(inc.Subject) == c.app && inc.SubjectType == "service" {
						list = inc
					}
				}
				if list == nil {
					return
				}
				q := query.NewQueryService(query.QueryServiceDeps{Store: p.store, AIOpsEngine: p.engine, ChangeEventRepo: p.db.ChangeEvents, AdminRepos: query.AdminRepos{Command: p.db.Command}})
				full, err = q.GetAIOpsIncidentDetail(ctx, list.ID)
				p.must(err)
				detail = &full.Incident
				chained, err = q.GetIncidentChain(ctx, list.ID, time.Now())
				p.must(err)
			}})
			if list == nil {
				t.Fatalf("没开：%d 起", len(out.incidents))
			}
			broke, healed := out.broke, out.broke.Add(c.lasts)
			// 情形里半分钟一格的请求记在格尾，头尾各差一格；再加上不满的那一分钟
			near := func(what string, got, want time.Time) {
				if d := got.Sub(want).Abs(); d > 90*time.Second {
					t.Errorf("%s %s，真的 %s", what, got.Format("15:04:05"), want.Format("15:04:05"))
				}
			}
			near("开始", list.StartedAt, broke)
			if list.EndedAt == nil {
				t.Fatal("好了二十分钟，列表还没写结束")
			}
			near("结束", *list.EndedAt, healed)
			seconds := int64(list.EndedAt.Sub(list.StartedAt) / time.Second)
			if list.ActiveSeconds != seconds {
				t.Errorf("列表坏了 %d 秒，起止差 %d 秒", list.ActiveSeconds, seconds)
			}
			if !detail.StartedAt.Equal(list.StartedAt) || detail.EndedAt == nil || !detail.EndedAt.Equal(*list.EndedAt) || detail.ActiveSeconds != list.ActiveSeconds {
				t.Errorf("详情与列表不同：%v 到 %v %d 秒", detail.StartedAt, detail.EndedAt, detail.ActiveSeconds)
			}
			stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339) }
			if rows := chained.Spread.Rows; len(rows) == 0 || rows[0].From != stamp(list.StartedAt) || rows[0].To == nil || *rows[0].To != stamp(*list.EndedAt) {
				t.Errorf("故障链源头那一行：%+v", rows)
			}
			for _, m := range full.Moments {
				if m.Kind == aiops.MomentStarted && !m.At.Equal(list.StartedAt) || m.Kind == aiops.MomentRecovered && !m.At.Equal(*list.EndedAt) {
					t.Errorf("来龙去脉的 %s 是 %v", m.Kind, m.At)
				}
			}
			for _, inc := range out.incidents {
				if inc.id != list.ID {
					continue
				}
				if len(inc.recovered) != 1 || inc.recovered[0].Sub(healed) > 11*time.Minute {
					t.Errorf("好了之后写成恢复：%v（好于 %v）", inc.recovered, healed)
				}
			}
			checkTold(t, c, out, list)
		})
	}
}

// checkTold 通知里写的开始与一共坏了多久，和列表是同一个数
func checkTold(t *testing.T, c exactCase, out detectionOutcome, list *aiops.Incident) {
	t.Helper()
	if c.toldWithin == 0 {
		if len(out.told) != 0 {
			t.Errorf("自己就好了的不用告诉：%v", out.told)
		}
		return
	}
	if len(out.told) == 0 || out.told[0].at.Sub(out.broke) > c.toldWithin {
		t.Fatalf("该在坏了 %v 之内告诉人：%+v", c.toldWithin, out.told)
	}
	first, last := fmt.Sprint(out.told[0].detail), fmt.Sprint(out.told[len(out.told)-1].detail)
	if m := startedText.FindStringSubmatch(first); m == nil || m[1] != list.StartedAt.UTC().Format("2006-01-02 15:04:05") {
		t.Errorf("第一条通知写的开始 %v，列表 %v：\n%s", m, list.StartedAt.UTC(), first)
	}
	m := totalText.FindStringSubmatch(last)
	if m == nil {
		t.Fatalf("恢复那条没写一共坏了多久：\n%s", last)
	}
	hours, _ := strconv.Atoi(m[1])
	minutes, _ := strconv.Atoi(m[2])
	if said, want := int64(hours*60+minutes), list.ActiveSeconds; said*60 > want+59 || said*60 < want-59 {
		t.Errorf("恢复那条写坏了 %d 分钟，列表 %d 秒", said, want)
	}
}
