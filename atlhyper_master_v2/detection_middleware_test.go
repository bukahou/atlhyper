package atlhyper_master_v2

import (
	"time"

	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/middleware/middlewaretroubles"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/middleware"
)

// 集群里的 Redis：不会淘汰的快满了该说；会淘汰的占满了、一开始就连不上的不该说

// sceneRedis 一个设了 1 GiB 上限的 Redis：淘汰策略、占着几成；silent 是从来没有连上过的
type sceneRedis struct {
	name, policy string
	pct          float64
	silent       bool
}

// middlewareReport Station 认出来的中间件；情形里没有 Redis 的为 nil（与旧的 Station 一样没有报）
func (w *sceneWorld) middlewareReport(now time.Time) *middleware.Report {
	if len(w.redis) == 0 {
		return nil
	}
	out := &middleware.Report{CheckedAt: now, Collecting: true}
	for _, r := range w.redis {
		limit, used := float64(1<<30), r.pct/100*(1<<30)
		one := middleware.Instance{Pod: r.name + "-0", Role: middleware.RoleRedis, State: middleware.StateUnreachable}
		if !r.silent {
			one.State, one.LastSeenAt, one.MemoryBytes = middleware.StateOK, &now, &used
			one.Redis = &middleware.RedisReading{EvictionPolicy: r.policy, MaxMemoryBytes: &limit}
		}
		out.Systems = append(out.Systems, middleware.System{ID: "redis/shop/" + r.name, Kind: middleware.KindRedis, Namespace: "shop", Name: r.name, State: one.State, LastSeenAt: one.LastSeenAt, Instances: []middleware.Instance{one}})
	}
	return out
}

func wireSceneMiddleware(conditions *alertcond.Service, store datahub.Store, settings database.SettingsRepository) {
	conditions.SetMiddleware(middlewaretroubles.NewWatcher(store, store, settings))
}

func watchedRedis(r sceneRedis) func(w *sceneWorld) {
	return func(w *sceneWorld) {
		w.keep("catalog", "orders", "report")
		one := r // 同一个情形会放不止一遍，各用各的
		w.redis = []*sceneRedis{&one}
	}
}

var middlewareScenes = []detectionScenario{
	{
		name: "Redis 内存快满了，清掉就好", group: groupFault, usual: shortUsual, world: watchedRedis(sceneRedis{name: "cache", policy: "noeviction", pct: 40}),
		want: detectionAnswer{on: []string{"shop/middleware/redis/cache"}, within: 8 * time.Minute, tell: true, toldWithin: 12 * time.Minute, firstSays: "cache", notices: 2, recovers: true},
		play: func(p *detectionPlay) {
			p.w.redis[0].pct = 88
			p.live(time.Hour)
			p.w.redis[0].pct = 40
			p.heal()
			p.steady(time.Hour)
		},
	},
	{
		name: "会淘汰的 Redis 一直占满", group: groupNormal, usual: shortUsual, world: watchedRedis(sceneRedis{name: "cache", policy: "allkeys-lru", pct: 40}),
		play: func(p *detectionPlay) {
			p.w.redis[0].pct = 99.5
			p.live(3 * time.Hour)
		},
	},
	{
		name: "有个 Redis 一开始就连不上", group: groupNormal, usual: shortUsual, world: watchedRedis(sceneRedis{name: "cache", silent: true}),
		play: func(p *detectionPlay) { p.live(3 * time.Hour) },
	},
}
