package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

var spreadStart = time.Date(2026, 1, 8, 10, 55, 0, 0, time.UTC)

// spreadChain 从开始前 8 分钟起、每分钟一格的链；values 不够长的后面补平时的数
func spreadChain(cells int, lanes ...model.ChainLane) *model.IncidentChain {
	from := spreadStart.Add(-lead)
	c := &model.IncidentChain{Window: model.ChainWindow{From: utc(from), To: utc(from.Add(time.Duration(cells-1) * time.Minute)), StepSeconds: 60}, Lanes: lanes}
	for i := range cells {
		c.Timestamps = append(c.Timestamps, utc(from.Add(time.Duration(i)*time.Minute)))
	}
	return c
}

func curve(cells int, usual float64, from int, bad ...float64) []*float64 {
	out := make([]*float64, cells)
	for i := range out {
		v := usual
		if i >= from && i < from+len(bad) {
			v = bad[i-from]
		}
		out[i] = &v
	}
	return out
}

func serviceLane(name, role, health string, values []*float64) model.ChainLane {
	return model.ChainLane{Key: "lane-" + name, Type: "service", Entity: model.ChainEntity{Key: "shop/service/" + name, Kind: "service", Name: name}, Role: role, Health: health, Status: "ok",
		Metric: &model.ChainMetric{Key: model.ChainMetricServiceP95, Unit: "ms"}, Values: values}
}

func at(minute int) string { return utc(spreadStart.Add(time.Duration(minute) * time.Minute)) }

// 冲高六分钟、之后回到平时；检测到二十一分钟后才记下信号，风险再过一阵才回落：红的只有冲高的那六分钟
func TestSpread_OnlyTheRealBadMinutes(t *testing.T) {
	c := spreadChain(40, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(40, 45, 8, 420, 1170, 980, 640, 560, 410)),
		serviceLane("gateway", model.ChainRolePropagated, model.ChainHealthProblem, curve(40, 50, 10, 900, 800, 700)))
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateRecovery, StartedAt: spreadStart, CreatedAt: spreadStart.Add(3 * time.Minute), DurationS: 25 * 60, SubjectName: "user", SubjectType: "service",
		What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(time.Hour), Notified: spreadStart.Add(5 * time.Minute), Signals: []aiops.MemberSignal{{EntityKey: "shop/service/user", FirstSeen: spreadStart.Add(21 * time.Minute)}}})
	rows := c.Spread.Rows
	if len(rows) != 2 {
		t.Fatalf("%+v", rows)
	}
	user := rows[0]
	if user.Role != model.SpreadSource || user.Shape != model.SpreadCurve || user.From != at(0) || user.To == nil || *user.To != at(6) || *user.Peak != 1170 || *user.Usual != 45 || user.LateSeconds != nil {
		t.Errorf("源头：%+v 到 %v", user, user.To)
	}
	if g := rows[1]; g.From != at(2) || *g.To != at(5) || g.LateSeconds == nil || *g.LateSeconds != 120 || g.Role != model.SpreadDragged {
		t.Errorf("跟着坏的：%+v", g)
	}
	if m := c.Spread.Marks; len(m) != 2 || m[0].Kind != model.SpreadMarkFound || m[0].At != at(3) || m[1].Kind != model.SpreadMarkNotified || m[1].At != at(5) {
		t.Errorf("%+v", m)
	}
}

// 还在坏的没有结束；已经回到平时好一阵的，事件还没关也写得出结束
func TestSpread_StillBad(t *testing.T) {
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart, What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}
	now := spreadStart.Add(11 * time.Minute)
	c := spreadChain(20, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(20, 45, 9, 400, 500, 510, 490, 520, 500, 505, 515, 500, 490, 510)))
	WithSpread(c, detail, SpreadFacts{Now: now})
	if r := c.Spread.Rows[0]; r.To != nil || r.From != at(1) {
		t.Errorf("还在坏：%+v %v", r, r.To)
	}
	c = spreadChain(20, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(20, 45, 9, 400, 500)))
	WithSpread(c, detail, SpreadFacts{Now: now})
	if r := c.Spread.Rows[0]; r.To == nil || *r.To != at(3) {
		t.Errorf("已经回来了：%+v %v", r, r.To)
	}
}

// 断的是副本：几个 Pod 合成一行，写断了几个，不拿内存曲线顶上；从外面打不开的写失败几次；数据库只有曲线，单列成没有单独检查过
func TestSpread_ReplicasNotMemory(t *testing.T) {
	pod := func(name, role string) model.ChainLane {
		return model.ChainLane{Key: "lane-" + name, Type: "pod", Entity: model.ChainEntity{Key: "edge/pod/" + name, Kind: "pod", Name: name}, Role: role, Health: model.ChainHealthProblem,
			Metric: &model.ChainMetric{Key: model.ChainMetricPodMemoryLimit, Unit: "percent"}, Values: curve(20, 17, 8, 60, 60)}
	}
	db := serviceLane("mysql:shop", model.ChainRoleContext, model.ChainHealthQuiet, curve(20, 5, 0))
	db.Type, db.Entity.Kind = "dependency", "mysql"
	c := spreadChain(20, pod("tunnel-a", model.ChainRoleRoot), pod("tunnel-b", model.ChainRolePropagated), db, serviceLane("auth", model.ChainRoleContext, model.ChainHealthQuiet, curve(20, 5, 0)),
		model.ChainLane{Key: "lane-host", Type: "external", Entity: model.ChainEntity{Kind: "external", Host: "shop.example.com"}, Role: model.ChainRolePropagated, Health: model.ChainHealthProblem, ProbeFailures: 4,
			Metric: &model.ChainMetric{Key: model.ChainMetricExternalTotal, Unit: "ms"}, Values: curve(20, 90, 8, 900, 900)})
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateStable, StartedAt: spreadStart, CreatedAt: spreadStart.Add(time.Minute), DurationS: 120, SubjectName: "tunnel", SubjectType: "deployment",
		What: &aiops.IncidentWhat{Kind: aiops.WhatContainer, Replicas: &aiops.WhatReplicas{Desired: 2, Down: 2}}}}
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(time.Hour)})
	rows := c.Spread.Rows
	if len(rows) != 2 || rows[0].Name != "tunnel" || rows[0].Shape != model.SpreadBand || rows[0].Replicas == nil || rows[0].Replicas.Down != 2 || rows[0].Lane != "lane-tunnel-a" || rows[0].From != at(0) || *rows[0].To != at(2) {
		t.Fatalf("%+v", rows)
	}
	if host := rows[1]; host.Name != "shop.example.com" || host.Shape != model.SpreadBand || host.Metric != nil || host.Failures != 4 {
		t.Errorf("%+v", host)
	}
	if s := c.Spread; len(s.Checked) != 1 || s.Checked[0].Name != "auth" || len(s.Unchecked) != 1 || s.Unchecked[0].Name != "mysql:shop" {
		t.Errorf("查过的 %+v、没有单独检查的 %+v", s.Checked, s.Unchecked)
	}
}

// 新版本起不来、旧的都在：那一行说的是新版本，断了 0 个
func TestSpread_NewVersionDown(t *testing.T) {
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart, SubjectName: "checkout", SubjectType: "deployment",
		What: &aiops.IncidentWhat{Kind: aiops.WhatNewVersion, Replicas: &aiops.WhatReplicas{Desired: 1}}}}
	c := spreadChain(20)
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(8 * time.Minute)})
	if len(c.Spread.Rows) != 1 {
		t.Fatalf("%+v", c.Spread.Rows)
	}
	if r := c.Spread.Rows[0]; r.Name != "checkout" || r.Replicas == nil || *r.Replicas != (model.SpreadReplicas{Desired: 1, NewVersionDown: true}) || r.Shape != model.SpreadBand || r.To != nil {
		t.Errorf("%+v %+v", r, r.Replicas)
	}
}

// 冲高两次、中间好了一阵：分成两段，中间不算坏；只隔一两格的不分开
func TestSpread_ApartWhenItRecovered(t *testing.T) {
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateStable, StartedAt: spreadStart, CreatedAt: spreadStart, DurationS: 25 * 60, What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}
	c := spreadChain(40, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(40, 45, 8, 900, 45, 45, 800, 45, 45, 45, 45, 1100, 1000)))
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(time.Hour)})
	r := c.Spread.Rows[0]
	if len(r.Bad) != 2 || r.Bad[0].From != at(0) || *r.Bad[0].To != at(4) || r.Bad[1].From != at(8) || *r.Bad[1].To != at(10) {
		t.Fatalf("%+v", r.Bad)
	}
	if r.From != at(0) || *r.To != at(10) {
		t.Errorf("起止是头一段的起、最后一段的止：%s %s", r.From, *r.To)
	}
}

// 入口自己报错、从外面也打不开的是同一个网址：两行都是源头，不写成自己带坏自己
func TestSpread_SameSiteIsNotDragged(t *testing.T) {
	entry := serviceLane("shop.example.com", model.ChainRoleRoot, model.ChainHealthProblem, curve(20, 0, 8, 100, 100))
	entry.Type, entry.Entity.Host, entry.Metric = "ingress", "shop.example.com", &model.ChainMetric{Key: model.ChainMetricIngressErrorRate, Unit: "percent"}
	outside := func(host string) model.ChainLane {
		return model.ChainLane{Key: "lane-out-" + host, Type: "external", Entity: model.ChainEntity{Kind: "external", Host: host}, Role: model.ChainRolePropagated, Health: model.ChainHealthProblem, ProbeFailures: 3}
	}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateStable, StartedAt: spreadStart, CreatedAt: spreadStart, DurationS: 120, What: &aiops.IncidentWhat{Kind: aiops.WhatUnreachable}}}
	c := spreadChain(20, entry, outside("shop.example.com"), outside("web.example.com"))
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(time.Hour)})
	roles := map[string]string{}
	for _, r := range c.Spread.Rows {
		roles[r.Type+" "+r.Name] = r.Role
	}
	if roles["external shop.example.com"] != model.SpreadSource || roles["external web.example.com"] != model.SpreadDragged || roles["ingress shop.example.com"] != model.SpreadSource {
		t.Errorf("%v", roles)
	}
}

// 源头服务自己的运行时（垃圾回收、连接池）也不对劲：是它自己，不写成跟着坏
func TestSpread_OwnRuntimeIsNotDragged(t *testing.T) {
	runtime := func(name string) model.ChainLane {
		return model.ChainLane{Key: "lane-rt-" + name, Type: "runtime", Entity: model.ChainEntity{Kind: "runtime", Name: name}, Role: model.ChainRolePropagated, Health: model.ChainHealthProblem}
	}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart, What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}
	c := spreadChain(20, serviceLane("checkout", model.ChainRoleRoot, model.ChainHealthProblem, curve(20, 45, 9, 400, 500)), runtime("checkout"), runtime("web"))
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(11 * time.Minute)})
	roles := map[string]string{}
	for _, r := range c.Spread.Rows {
		roles[r.Type+" "+r.Name] = r.Role
	}
	if roles["runtime checkout"] != model.SpreadSource || roles["runtime web"] != model.SpreadDragged {
		t.Errorf("%v", roles)
	}
}

// 平时多少与标题同一个数：开始之前那一小段已经在变坏时，不拿它当平时
func TestSpread_UsualFromIncident(t *testing.T) {
	usual := 280.0
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart,
		What: &aiops.IncidentWhat{Kind: aiops.WhatSlow, Number: &aiops.WhatNumber{Unit: "ms", Usual: &usual}}}}
	c := spreadChain(20, serviceLane("checkout", model.ChainRoleRoot, model.ChainHealthProblem, curve(20, 490, 9, 1200, 1300)), serviceLane("web", model.ChainRolePropagated, model.ChainHealthProblem, curve(20, 60, 9, 900, 900)))
	WithSpread(c, detail, SpreadFacts{Now: spreadStart.Add(11 * time.Minute)})
	if r := c.Spread.Rows; r[0].Usual == nil || *r[0].Usual != 280 || r[1].Usual == nil || *r[1].Usual != 60 {
		t.Errorf("源头用标题的，别的用自己的：%+v", r)
	}
}

// 每一处写明是哪个服务：服务、它的运行时、跑它的工作负载都写；节点、副本、数据库、网址不是服务
func TestSpread_SaysWhichService(t *testing.T) {
	node := model.ChainLane{Key: "lane-node-1", Type: "node", Entity: model.ChainEntity{Key: "_cluster/node/node-1", Kind: "node", Name: "node-1"}, Role: model.ChainRolePropagated, Health: model.ChainHealthProblem, Status: "ok"}
	runtime := serviceLane("cart", model.ChainRolePropagated, model.ChainHealthProblem, curve(20, 45, 9, 400, 500, 510))
	runtime.Type, runtime.Entity.Kind, runtime.Entity.Namespace, runtime.Entity.Environment = "runtime", "runtime", "shop", "staging"
	c := spreadChain(20, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(20, 45, 8, 400, 500, 510)), runtime, node)
	WithSpread(c, &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart, What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}, SpreadFacts{Now: spreadStart.Add(11 * time.Minute)})
	got := map[string]*model.SpreadService{}
	for _, r := range c.Spread.Rows {
		got[r.Name] = r.Service
	}
	if s := got["user"]; s == nil || *s != (model.SpreadService{Name: "user"}) {
		t.Errorf("服务：%+v", s)
	}
	if s := got["cart"]; s == nil || *s != (model.SpreadService{Namespace: "shop", Name: "cart", Environment: "staging"}) {
		t.Errorf("运行时是那个服务自己的：%+v", s)
	}
	if s, ok := got["node-1"]; !ok || s != nil {
		t.Errorf("节点不是服务：%v %+v", ok, s)
	}

	// 坏的是工作负载的副本：照工作负载的名字认
	down := spreadChain(20)
	WithSpread(down, &aiops.IncidentDetail{Incident: aiops.Incident{State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart, SubjectType: "deployment", SubjectNamespace: "shop", SubjectName: "web",
		What: &aiops.IncidentWhat{Kind: aiops.WhatContainer, Replicas: &aiops.WhatReplicas{Desired: 2, Down: 1}}}}, SpreadFacts{Now: spreadStart.Add(11 * time.Minute)})
	if s := down.Spread.Rows[0].Service; s == nil || *s != (model.SpreadService{Namespace: "shop", Name: "web"}) {
		t.Errorf("工作负载：%+v", s)
	}
}
