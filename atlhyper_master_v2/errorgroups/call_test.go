package errorgroups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 出错的是调用别人的那一段：按「调的是谁」分开；对端是内容级，只给 traces.read
var (
	keyCallMedia = apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Operation: "POST /media.v1.AlbumService/GetByID", Peer: "media.shop.svc"}
	keyCallAuth  = apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Operation: "POST /media.v1.AlbumService/GetByID", Peer: "auth.shop.svc"}
)

func TestFingerprint_Peer(t *testing.T) {
	if Fingerprint(keyCallMedia) == Fingerprint(keyCallAuth) {
		t.Error("调的对端不同，应是两种错误")
	}
	// 收请求一侧（没有对端）的旧指纹与加对端之前一样：服务、类型、操作三项；指纹另加命名空间（第 4 版），与旧指纹不同
	b, _ := json.Marshal([3]string{keyTimeout.Service, keyTimeout.ErrorType, keyTimeout.Operation})
	sum := sha256.Sum256(b)
	want := hex.EncodeToString(sum[:])[:model.ErrorFingerprintLen]
	if LegacyFingerprint(keyTimeout) != want {
		t.Errorf("没有对端的种类旧指纹变了：%s，原来 %s", LegacyFingerprint(keyTimeout), want)
	}
	if Fingerprint(keyTimeout) == want {
		t.Error("指纹要带命名空间，与旧指纹不同")
	}
}

func callStat(k apm.ErrorGroupKey, n int64, at time.Time) apm.ErrorGroupStat {
	return apm.ErrorGroupStat{ErrorGroupKey: k, Count: n, Traces: n, FirstAt: at, LastAt: at, StatusCode: 404, Method: "POST",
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
		if !call.Call || call.StatusCode != 404 || call.Method != "POST" {
			t.Errorf("调用那一种：call=%v status=%d method=%q", call.Call, call.StatusCode, call.Method)
		}
		// 被调的路径是内容级：0 级隐去、只留方法；有 traces.read 的同一请求拿得到（阳性对照）
		wantOp := ""
		if canRead {
			wantOp = keyCallMedia.Operation
		}
		if call.Operation != wantOp || call.OperationHidden == canRead {
			t.Errorf("traces.read=%v：operation=%q hidden=%v", canRead, call.Operation, call.OperationHidden)
		}
		if own.Operation != keyTimeout.Operation || own.OperationHidden {
			t.Errorf("收请求那一种的操作名照给：%+v", own)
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
	var last command.QueryTracesParams // 查单个分组的那一次（之后还有一次取上下游关联的列表查询）
	for _, c := range agent.calls {
		if c.Group {
			last = c
		}
	}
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

// 错误详情：0 级同样隐去被调的路径与对端
func TestDetail_CallGroup_HiddenForVisitors(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{callStat(keyCallMedia, 5, now.Add(-10*time.Minute))}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, now)
	ctx := context.Background()
	if _, err := s.refreshSegment(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	for _, canRead := range []bool{false, true} {
		d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyCallMedia), From: now.Add(-time.Hour), To: now, CanReadContent: canRead})
		if err != nil {
			t.Fatal(err)
		}
		g := d.Group
		if canRead && (g.Operation != keyCallMedia.Operation || g.Peer != keyCallMedia.Peer || g.OperationHidden || g.PeerHidden) {
			t.Errorf("有 traces.read：%+v", g)
		}
		if !canRead && (g.Operation != "" || g.Peer != "" || !g.OperationHidden || !g.PeerHidden || g.Method != "POST" || g.StatusCode != 404 || len(d.Samples) != 0) {
			t.Errorf("0 级：%+v samples=%d", g, len(d.Samples))
		}
	}
}
