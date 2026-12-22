package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 调用方的问题（4xx 等）与服务端的错误分开：类别是「同一种」的一部分，指纹带上它（服务端的指纹不变）；
// 列表每一种标出类别、能按类别筛、汇总按类别各数一份
var keyCallNotFound = apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Operation: "POST /history.v1.HistoryService/GetProgress", Peer: "history.shop.svc", Class: apm.ErrorClassClient}

func TestFingerprint_Class(t *testing.T) {
	server := keyCallNotFound
	server.Class = ""
	if Fingerprint(keyCallNotFound) == Fingerprint(server) {
		t.Error("同一个调用的 4xx 与 5xx 应是两种错误")
	}
	if Fingerprint(keyCallMedia) != Fingerprint(apm.ErrorGroupKey{Service: keyCallMedia.Service, Namespace: "shop", Operation: keyCallMedia.Operation, Peer: keyCallMedia.Peer}) {
		t.Error("服务端那一类的指纹与加类别之前相同")
	}
}

func TestList_Classes(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{
			callStat(keyCallNotFound, 40, now.Add(-10*time.Minute)),
			callStat(keyCallMedia, 3, now.Add(-10*time.Minute)),
			stat(keyTimeout, 2, now.Add(-10*time.Minute)),
		}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, now)
	ctx := context.Background()

	all, err := s.List(ctx, ListQuery{ClusterID: "c1", From: now.Add(-time.Hour), To: now})
	if err != nil {
		t.Fatal(err)
	}
	classOf := map[string]string{}
	for _, it := range all.Items {
		classOf[it.Fingerprint] = it.Class
	}
	if classOf[Fingerprint(keyCallNotFound)] != model.ErrorClassClient || classOf[Fingerprint(keyCallMedia)] != model.ErrorClassServer ||
		classOf[Fingerprint(keyTimeout)] != model.ErrorClassServer {
		t.Errorf("每一种的类别：%v", classOf)
	}
	if c := all.Summary.ByClass; c.Server.Kinds != 2 || c.Server.Occurrences != 5 || c.Client.Kinds != 1 || c.Client.Occurrences != 40 {
		t.Errorf("按类别的汇总：%+v", c)
	}
	// 两类都列，服务端的排前面（同类里按次数从多到少）：调用方的问题次数多也不压在真故障上面
	order := []string{}
	for _, it := range all.Items {
		order = append(order, it.Class)
	}
	if len(all.Items) != 3 || all.Items[0].Fingerprint != Fingerprint(keyCallMedia) || all.Items[1].Fingerprint != Fingerprint(keyTimeout) || all.Items[2].Class != model.ErrorClassClient {
		t.Errorf("服务端的在前、同类按次数：%v", order)
	}

	only, err := s.List(ctx, ListQuery{ClusterID: "c1", From: now.Add(-time.Hour), To: now, Class: model.ErrorClassServer})
	if err != nil {
		t.Fatal(err)
	}
	if len(only.Items) != 2 || only.Summary.Kinds != 2 || only.Summary.Occurrences != 5 {
		t.Errorf("只看服务端的：%d 种，汇总 %+v", len(only.Items), only.Summary)
	}
	if only.Summary.ByClass != all.Summary.ByClass {
		t.Errorf("按类别的汇总不随筛选变（给切换的标签用）：%+v", only.Summary.ByClass)
	}
}

// 详情查单个分组要带上类别（从库里读回），否则同一个调用的 4xx 与 5xx 会混在一起
func TestDetail_ClassFromStore(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{callStat(keyCallNotFound, 5, now.Add(-10*time.Minute))}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, now)
	ctx := context.Background()
	if _, err := s.refreshSegment(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyCallNotFound), From: now.Add(-time.Hour), To: now}); err != nil {
		t.Fatal(err)
	}
	if last := agent.calls[len(agent.calls)-1]; !last.Group || last.Class != apm.ErrorClassClient {
		t.Errorf("查单个分组要带上类别：%+v", last)
	}
}

// 调用方的问题按同一套「变多」门槛判：变多时列表给一个单独的提示（不标红、不开事件），服务端的照旧
func TestList_ClientRising(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	keyAuth := apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Operation: "GET /api/me", Class: apm.ErrorClassClient}
	var baseline int64 = 14
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800,
			Groups:       []apm.ErrorGroupStat{stat(keyAuth, 60, from), stat(keyTimeout, 2, from)},
			BaselineDays: 7, Baseline: []apm.ErrorGroupBaseline{{ErrorGroupKey: keyAuth, Count: baseline}},
			ServiceRequests: map[string]int64{}}
	}}
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	old := t0.Add(-72 * time.Hour)
	if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: Fingerprint(keyAuth), Service: keyAuth.Service, Namespace: "shop",
		Operation: keyAuth.Operation, Class: keyAuth.Class, FirstSeen: old, LastSeen: old, Scheme: apm.ErrorGroupScheme}); err != nil {
		t.Fatal(err)
	}
	l, err := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to, Class: model.ErrorClassServer})
	if err != nil {
		t.Fatal(err)
	}
	if l.ClientRising == nil || l.ClientRising.Kinds != 1 || l.ClientRising.Occurrences != 60 {
		t.Fatalf("调用方的问题变多（只看服务端的时也给）：%+v", l.ClientRising)
	}
	baseline = 140
	s.query = newAgentQuery(agent) // 不用缓存里的上一份
	if l, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to}); l.ClientRising != nil {
		t.Errorf("没到门槛：不提示：%+v", l.ClientRising)
	}
}
