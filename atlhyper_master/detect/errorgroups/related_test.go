package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 同一次失败在上下游各算一种：调用一侧「调 media 的 POST /x」与 media 自己收请求的「POST /x」按操作名（与类别）对上，
// 互相标「下游也出错 / 上游调它时也出错」；只给有 traces.read 的人（调用一侧的路径是内容级）
func TestList_RelatedAcrossCallAndServer(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	keyMediaServer := apm.ErrorGroupKey{Service: "media", Namespace: "shop", Operation: keyCallMedia.Operation}
	keyOtherOp := apm.ErrorGroupKey{Service: "media", Namespace: "shop", Operation: "POST /media.v1.AlbumService/List"}
	keyClientSide := apm.ErrorGroupKey{Service: "media", Namespace: "shop", Operation: keyCallMedia.Operation, Class: apm.ErrorClassClient}
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{
			callStat(keyCallMedia, 5, now.Add(-10*time.Minute)), stat(keyMediaServer, 5, now.Add(-10*time.Minute)),
			stat(keyOtherOp, 1, now.Add(-10*time.Minute)), stat(keyClientSide, 2, now.Add(-10*time.Minute)),
		}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, now)
	ctx := context.Background()
	l, err := s.List(ctx, ListQuery{ClusterID: "c1", From: now.Add(-time.Hour), To: now, CanReadContent: true})
	if err != nil {
		t.Fatal(err)
	}
	byFP := map[string]model.ErrorGroupItem{}
	for _, it := range l.Items {
		byFP[it.Fingerprint] = it
	}
	call, server := byFP[Fingerprint(keyCallMedia)], byFP[Fingerprint(keyMediaServer)]
	if len(call.Related) != 1 || call.Related[0].Fingerprint != Fingerprint(keyMediaServer) || call.Related[0].Direction != model.ErrorRelatedDownstream || call.Related[0].Service != "media" {
		t.Errorf("调用一侧标出下游也出错：%+v", call.Related)
	}
	if len(server.Related) != 1 || server.Related[0].Fingerprint != Fingerprint(keyCallMedia) || server.Related[0].Direction != model.ErrorRelatedUpstream || server.Related[0].Service != "gateway" {
		t.Errorf("被调一侧标出上游调它时也出错：%+v", server.Related)
	}
	if r := byFP[Fingerprint(keyOtherOp)].Related; len(r) != 0 {
		t.Errorf("操作名不同的不对：%+v", r)
	}
	if r := byFP[Fingerprint(keyClientSide)].Related; len(r) != 0 {
		t.Errorf("类别不同（4xx 与 5xx）的不对：%+v", r)
	}

	guest, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: now.Add(-time.Hour), To: now})
	for _, it := range guest.Items {
		if it.Related == nil || len(it.Related) != 0 {
			t.Errorf("没有 traces.read 不给这层关系（空数组）：%+v", it.Related)
		}
	}

	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyMediaServer), From: now.Add(-time.Hour), To: now, CanReadContent: true})
	if err != nil || len(d.Group.Related) != 1 || d.Group.Related[0].Direction != model.ErrorRelatedUpstream {
		t.Errorf("详情里同样给：%+v %v", d, err)
	}
}
