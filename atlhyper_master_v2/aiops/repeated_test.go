package aiops

import (
	"testing"
	"time"
)

func TestRepeatedOf(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	rule := RepeatRule{Min: 3, Again: 7 * 24 * time.Hour}
	var list []*Incident
	add := func(id, subject, kind string, daysAgo, recurrence int) *Incident {
		at := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
		inc := &Incident{ID: id, Subject: subject, StartedAt: at, Recurrence: recurrence, What: &IncidentWhat{Kind: kind}, IncidentEpisodes: IncidentEpisodes{LastActiveAt: at}}
		list = append(list, inc)
		return inc
	}
	const web, db, api, cart, old, planned = "shop/ingress/web", "shop/deployment/db", "shop/deployment/api", "shop/deployment/cart", "shop/deployment/old", "shop/deployment/planned"
	for i, d := range []int{2, 9, 20} { // 同一种事三起，两天前又出过
		add([]string{"w1", "w2", "w3"}[i], web, WhatUnreachable, d, 0)
	}
	add("w9", web, WhatContainer, 1, 0)     // 同一个对象的另一种事只有一起
	for i, d := range []int{8, 9, 10, 11} { // 四起，但最近 7 天没再出
		add([]string{"o1", "o2", "o3", "o4"}[i], old, WhatContainer, d, 0)
	}
	add("a1", api, WhatContainer, 1, 0) // 三起，各是各的事
	add("a2", api, WhatRestarted, 2, 0)
	add("a3", api, WhatUnreachable, 3, 0)
	add("d1", db, WhatRestarted, 3, 2)         // 只有一起，自己好了又坏过两次
	c := add("c1", cart, WhatContainer, 12, 2) // 12 天前开始、昨天又坏过
	c.LastActiveAt = now.Add(-24 * time.Hour)
	for i := range 4 { // 计划内的不算
		add([]string{"p1", "p2", "p3", "p4"}[i], planned, WhatContainer, i, 0).Expected = &IncidentExpected{Kind: "maintenance"}
	}

	got := map[string]IncidentRepeat{}
	for _, r := range RepeatedOf(list, rule, now) {
		got[r.IncidentID] = r.Repeat
	}
	if len(got) != 3 {
		t.Fatalf("按对象与同一种事各收成一行：%+v", got)
	}
	if w := got["w1"]; w.Times != 3 || w.PreviousAt == nil || !w.PreviousAt.Equal(now.Add(-9*24*time.Hour)) {
		t.Errorf("列最近的那一起，写第几次、上一次是什么时候：%+v", got)
	}
	if d := got["d1"]; d.Times != 3 || d.PreviousAt != nil {
		t.Errorf("一起里好了又坏过的也算次数：%+v", got["d1"])
	}
	if got["c1"].Times != 3 {
		t.Errorf("最近又坏过就算，不看是哪天开始的：%+v", got)
	}
}

// 以前的事件对象不带环境、「变慢」只记成延迟信号：与现在的写法是同一个对象的同一种事。同名的服务有几个环境时各算各的
func TestRepeatedOf_OldAndNewShapes(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	rule := RepeatRule{Min: 3, Again: 7 * 24 * time.Hour}
	at := func(id, subject string, what *IncidentWhat, daysAgo int) *Incident {
		start := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
		return &Incident{ID: id, Subject: subject, StartedAt: start, What: what, IncidentEpisodes: IncidentEpisodes{LastActiveAt: start}}
	}
	slow, slowOld := &IncidentWhat{Kind: WhatSlow, Signal: SignalAPMLatency}, &IncidentWhat{Kind: WhatSignal, Signal: SignalAPMLatency}
	list := []*Incident{
		at("u4", "shop/service/user@prod", slow, 0), at("u3", "shop/service/user@prod", slow, 1), at("u2", "shop/service/user", slowOld, 15), at("u1", "shop/service/user", slowOld, 16),
		at("g3", "shop/service/gateway@dev", slow, 1), at("g2", "shop/service/gateway@prod", slow, 2), at("g1", "shop/service/gateway@prod", slow, 3),
	}
	got := RepeatedOf(list, rule, now)
	if len(got) != 1 || got[0].IncidentID != "u4" || got[0].Repeat.Times != 4 {
		t.Errorf("%+v", got)
	}
	for old, want := range map[string]string{SignalAPMLatency: WhatSlow, SignalAPMErrors: WhatFailing, SignalLogErrors: WhatErrorLogs, SignalRuntime: WhatSignal + "/" + SignalRuntime} {
		if m := (&IncidentWhat{Kind: WhatSignal, Signal: old}).Matter(); m != want {
			t.Errorf("%s 是哪一种事：%q，应为 %q", old, m, want)
		}
	}
}
