// Package middlewarehealth 一套数据库、缓存现在好不好。页面、先后、提醒、AI 都用这一个判断，多少算有事见 model/middleware_status.go
package middlewarehealth

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/middleware"
)

// Judge 一套给页面的样子，好坏都判好了
func Judge(src *middleware.System) model.MiddlewareSystem {
	out := convert.MiddlewareSystem(src)
	var states []model.ViewStatus
	for i := range out.Instances {
		one := &out.Instances[i]
		switch worked := src.Instances[i].LastSeenAt != nil; {
		case src.Instances[i].State == middleware.StateAccountRejected && worked:
			one.Status = model.MiddlewareStatusOf(model.MiddlewareStatusAccountStopped)
		case src.Instances[i].State == middleware.StateUnreachable && !worked: // 多半是网络策略不让 Station 连，应用照样在用
			one.Status.Tone = model.ToneUnknown
		}
		found := ofInstance(one, &src.Instances[i])
		status := []model.ViewStatus{one.Status}
		for _, f := range found {
			status = append(status, model.ViewStatus{Tone: f.Tone, Code: f.Code})
		}
		one.Status = model.WorstMiddlewareStatus(status...)
		states, out.Findings = append(states, one.Status), append(out.Findings, found...)
		at := slices.IndexFunc(out.Roles, func(r model.MiddlewareRole) bool { return r.Role == one.Role })
		if at < 0 {
			at, out.Roles = len(out.Roles), append(out.Roles, model.MiddlewareRole{Role: one.Role})
		}
		out.Roles[at].Total++
		if one.Status.Tone == model.ToneOK {
			out.Roles[at].OK++
		}
	}
	for _, f := range ofStorage(out.Storage) {
		states, out.Findings = append(states, model.ViewStatus{Tone: f.Tone, Code: f.Code}), append(out.Findings, f)
	}
	slices.SortStableFunc(out.Findings, func(a, b model.MiddlewareFinding) int {
		return model.CompareMiddlewareStatus(model.ViewStatus{Tone: a.Tone, Code: a.Code}, model.ViewStatus{Tone: b.Tone, Code: b.Code})
	})
	out.Status = model.WorstMiddlewareStatus(states...)
	return out
}

func ofInstance(one *model.MiddlewareInstance, src *middleware.Instance) (out []model.MiddlewareFinding) {
	add := func(tone model.Tone, code string, f model.MiddlewareFinding) {
		f.Pod, f.Tone, f.Code = one.Pod, tone, code
		out = append(out, f)
	}
	if one.Status.Tone == model.ToneCrit || one.Status.Tone == model.ToneWarn { // 没有在跑、连不上、账号不认了：Station 报的
		add(one.Status.Tone, one.Status.Code, model.MiddlewareFinding{})
	}
	full := func(code string, u *model.MiddlewareUsage) {
		if u == nil || u.Pct == nil || *u.Pct < model.MiddlewareFullWarnPct {
			return
		}
		tone := model.ToneWarn
		if *u.Pct >= model.MiddlewareFullCritPct {
			tone = model.ToneCrit
		}
		add(tone, code, model.MiddlewareFinding{Value: &u.Used, Limit: u.Limit, Pct: u.Pct})
	}
	full(model.MiddlewareStatusConnectionsFull, one.Connections)
	if r := one.Redis; r != nil {
		if r.EvictionPolicy == "noeviction" { // 没有问到淘汰策略时说不准满了会怎样，不判
			full(model.MiddlewareStatusMemoryFull, one.Memory)
		}
		if n := r.RejectedConnections; n != nil && *n > 0 {
			add(model.ToneWarn, model.MiddlewareStatusConnectionsRejected, model.MiddlewareFinding{Value: n})
		}
		if n := r.EvictedPerMinute; n != nil && src.Redis.EvictedUsual != nil && evictsALot(*n, src.Redis.EvictedUsual) {
			add(model.ToneWarn, model.MiddlewareStatusEvicting, model.MiddlewareFinding{Value: n, Limit: &src.Redis.EvictedUsual.PerMinute})
		}
	}
	if rep := one.Replication; rep != nil {
		switch {
		case !rep.LinkUp:
			add(model.ToneCrit, model.MiddlewareStatusLinkDown, model.MiddlewareFinding{})
		case rep.LagBytes != nil && *rep.LagBytes >= model.MiddlewareLagBytes, rep.SilentSeconds != nil && *rep.SilentSeconds >= model.MiddlewareSilentSeconds:
			f := model.MiddlewareFinding{Seconds: rep.SilentSeconds}
			if rep.LagBytes != nil {
				f.Value = number(float64(*rep.LagBytes))
			}
			add(model.ToneWarn, model.MiddlewareStatusLagging, f)
		case src.Database != nil && src.Database.Replication.BehindFor != nil && *src.Database.Replication.BehindFor >= model.MiddlewareBehindFor:
			add(model.ToneWarn, model.MiddlewareStatusBehind, model.MiddlewareFinding{Seconds: rep.LagSeconds})
		}
	}
	return out
}

func evictsALot(now float64, usual *middleware.Usual) bool {
	return usual.Hours >= model.MiddlewareEvictMinHours && now >= model.MiddlewareEvictMinPerMinute && now >= model.MiddlewareEvictTimes*usual.PerMinute
}

func ofStorage(s *model.MiddlewareStorage) (out []model.MiddlewareFinding) {
	if s == nil {
		return nil
	}
	for _, one := range []struct {
		n    int
		tone model.Tone
		code string
	}{
		{s.StoresDown, model.ToneCrit, model.MiddlewareStatusStoresDown},
		// 一个存储节点没有声音时，PD 先算 disconnected，十分钟后改算 unhealthy，再久才算 down
		{s.StoresDisconnected + s.StoresUnhealthy, model.ToneWarn, model.MiddlewareStatusStoresDisconnected},
		{s.StoresLowSpace, model.ToneWarn, model.MiddlewareStatusLowSpace},
		{s.RegionsMissingPeer + s.RegionsDownPeer, model.ToneWarn, model.MiddlewareStatusReplicasMissing},
	} {
		if one.n > 0 {
			out = append(out, model.MiddlewareFinding{Tone: one.tone, Code: one.code, Value: number(float64(one.n))})
		}
	}
	return out
}

func number(v float64) *float64 { return &v }
