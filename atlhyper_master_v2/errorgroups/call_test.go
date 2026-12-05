package errorgroups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 出错的是调用别人的那一段：按「调的是谁」分开；对端是内容级，只给 traces.read
var (
	keyCallMedia = apm.ErrorGroupKey{Service: "gateway", Operation: "POST /media.v1.AlbumService/GetByID", Peer: "media.shop.svc"}
	keyCallAuth  = apm.ErrorGroupKey{Service: "gateway", Operation: "POST /media.v1.AlbumService/GetByID", Peer: "auth.shop.svc"}
)

func TestFingerprint_Peer(t *testing.T) {
	if Fingerprint(keyCallMedia) == Fingerprint(keyCallAuth) {
		t.Error("调的对端不同，应是两种错误")
	}
	// 收请求一侧（没有对端）的指纹与加对端之前一样：服务、类型、操作三项
	b, _ := json.Marshal([3]string{keyTimeout.Service, keyTimeout.ErrorType, keyTimeout.Operation})
	sum := sha256.Sum256(b)
	if want := hex.EncodeToString(sum[:])[:model.ErrorFingerprintLen]; Fingerprint(keyTimeout) != want {
		t.Errorf("没有对端的种类指纹变了：%s，原来 %s", Fingerprint(keyTimeout), want)
	}
}

func callStat(k apm.ErrorGroupKey, n int64, at time.Time) apm.ErrorGroupStat {
	return apm.ErrorGroupStat{ErrorGroupKey: k, Namespace: "shop", Count: n, Traces: n, FirstAt: at, LastAt: at, StatusCode: 404,
		Samples: []apm.ErrorSample{{TraceID: "t1", SpanID: "s1", Timestamp: at, StatusCode: 404, RootService: "gateway", RootOperation: "GET /api/tracks/{id}"}}}
}

func TestList_CallGroups_PeerOnlyForContentReaders(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{callStat(keyCallMedia, 5, now.Add(-10*time.Minute)), stat(keyTimeout, 2, now.Add(-10*time.Minute))}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, now)
	ctx := context.Background()
	for _, canRead := range []bool{false, true} {
		l, err := s.List(ctx, ListQuery{ClusterID: "c1", From: now.Add(-time.Hour), To: now, CanReadContent: canRead})
		if err != nil {
			t.Fatal(err)
		}
		var call, own *model.ErrorGroupItem
		for i := range l.Items {
			if l.Items[i].Service == "gateway" {
				call = &l.Items[i]
			} else {
				own = &l.Items[i]
			}
		}
		if call == nil || own == nil {
			t.Fatalf("两种都要在：%+v", l.Items)
		}
		if !call.Call || call.StatusCode != 404 || call.Operation != keyCallMedia.Operation {
			t.Errorf("调用那一种：call=%v status=%d op=%q", call.Call, call.StatusCode, call.Operation)
		}
		if call.Fingerprint != Fingerprint(keyCallMedia) {
			t.Errorf("指纹要带对端：%s", call.Fingerprint)
		}
		wantPeer := ""
		if canRead {
			wantPeer = keyCallMedia.Peer
		}
		if call.Peer != wantPeer || call.PeerHidden == canRead {
			t.Errorf("traces.read=%v：peer=%q hidden=%v", canRead, call.Peer, call.PeerHidden)
		}
		if own.Call || own.Peer != "" || own.PeerHidden {
			t.Errorf("收请求那一种没有对端：%+v", own)
		}
	}
}

func TestDetail_CallGroup_KeyAndSamples(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{callStat(keyCallMedia, 5, now.Add(-10*time.Minute))}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, now)
	ctx := context.Background()
	if _, err := s.refreshSegment(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	fp := Fingerprint(keyCallMedia)
	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: now.Add(-time.Hour), To: now, CanReadContent: true})
	if err != nil {
		t.Fatal(err)
	}
	last := agent.calls[len(agent.calls)-1]
	if !last.Group || last.Peer != keyCallMedia.Peer || last.Operation != keyCallMedia.Operation {
		t.Errorf("查单个分组要带上对端（从库里读回）：%+v", last)
	}
	if len(d.Samples) != 1 {
		t.Fatalf("样例：%+v", d.Samples)
	}
	sm := d.Samples[0]
	if sm.RootOperation != "GET /api/tracks/{id}" || sm.RootService != "gateway" || sm.StatusCode != 404 || sm.Peer != keyCallMedia.Peer {
		t.Errorf("样例写出根请求、被调方与状态码：%+v", sm)
	}
}
