package probes

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// 曲线所选的这段时间里有一次没打开、最近 10 次都打开了：说明仍给出那一次（与曲线同一段），是谁回的按正常时的媒体类型比
func TestSeries_FailureInWindowEvenWhenRecentAttemptsOK(t *testing.T) {
	recent := make([]probe.Attempt, 10)
	for i := range recent {
		recent[i] = probe.Attempt{At: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339), StatusCode: 200, HeadersKnown: true, ContentType: "application/json"}
	}
	failedAt := now.Add(-40 * time.Minute).Format(time.RFC3339)
	cmds := &fakeCmds{
		latest: []probe.HostLatest{{Host: "shop.example.com", Attempts: recent}},
		series: []probe.HostBuckets{{Host: "shop.example.com", Buckets: []probe.Bucket{
			{At: now.Add(-41 * time.Minute).Format(time.RFC3339), Count: 2, Class2: 1, Class5: 1},
			{At: now.Add(-10 * time.Minute).Format(time.RFC3339), Count: 2, Class2: 2},
		}}},
		lastFailure: []probe.Attempt{{At: failedAt, StatusCode: 502, HeadersKnown: true, Server: "gw-a", ContentType: "text/html"}},
	}
	s, _ := newTestService(cmds)
	got, err := s.Series(context.Background(), "c1", "shop.example.com", "1h")
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 4 || got.Failed != 1 {
		t.Fatalf("这段时间的次数与没打开的次数由后端算：%d / %d", got.Count, got.Failed)
	}
	f := got.LastFailure
	if f == nil || f.At != failedAt || f.StatusCode != 502 || f.Responder == nil || f.Responder.Server != "gw-a" ||
		f.Responder.UsualContentType != "application/json" || f.Responder.ContentTypeMatch != "different" {
		t.Fatalf("这段时间里最近一次没打开的、是谁回的：%+v", f)
	}
	if cmds.params["since"] != "1h0m0s" || cmds.params["host"] != "shop.example.com" || cmds.params["expect"] != probe.Expect2xx3xx {
		t.Errorf("查最近一次没打开的与曲线同一段、按这个域名的期望：%v", cmds.params)
	}

	// 对照：这段时间都打开了 ⇒ 没有那一次，也不另发查询
	ok := &fakeCmds{series: []probe.HostBuckets{{Host: "shop.example.com", Buckets: []probe.Bucket{{At: now.Format(time.RFC3339), Count: 3, Class2: 2, Class3: 1}}}}}
	s2, _ := newTestService(ok)
	all, err := s2.Series(context.Background(), "c1", "shop.example.com", "1h")
	if err != nil || all.Failed != 0 || all.Count != 3 || all.LastFailure != nil {
		t.Fatalf("都打开了：%+v %v", all, err)
	}
	for _, a := range ok.actions {
		if a == command.ProbesLastFailure {
			t.Error("都打开了不再查最近一次没打开的")
		}
	}

	// 旧版 Agent 不认得这个查询：次数照给，那一次为 null（不知道），曲线不受影响
	old := &fakeCmds{series: cmds.series, failSub: command.ProbesLastFailure}
	s3, _ := newTestService(old)
	if g, err := s3.Series(context.Background(), "c1", "shop.example.com", "1h"); err != nil || g.Failed != 1 || g.LastFailure != nil || len(g.Points) != 2 {
		t.Errorf("旧版 Agent：%+v %v", g, err)
	}
}

// 时段由后端定：顶栏的 15 分钟有自己的一档；不给时用默认（自定义起止时页面不给）
func TestSeries_WindowFromTopBar(t *testing.T) {
	s, _ := newTestService(&fakeCmds{})
	got, err := s.Series(context.Background(), "c1", "shop.example.com", "15m")
	if err != nil || got.Window != "15m" || got.BucketSeconds != 60 {
		t.Errorf("15 分钟：%+v %v", got, err)
	}
	if got, err := s.Series(context.Background(), "c1", "shop.example.com", ""); err != nil || got.Window != DefaultSeriesWindow {
		t.Errorf("默认：%+v %v", got, err)
	}
}
