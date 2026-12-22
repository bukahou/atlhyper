package processor

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func apmSnap(clusterID string, seq uint64, latest ...int64) *cluster.ClusterSnapshot {
	s := orderSnap(clusterID, "run-1", seq, int(seq)*10)
	for i, at := range latest {
		s.OTel.APMServices = append(s.OTel.APMServices, apm.APMService{Namespace: "shop", Name: []string{"gateway", "checkout"}[i], LatestSpanUnixNano: at})
	}
	return s
}

func repeatedFlags(t *testing.T, r *orderRig, clusterID string) []bool {
	t.Helper()
	s, _ := r.store.GetSnapshot(clusterID)
	out := make([]bool, 0, len(s.OTel.APMServices))
	for _, row := range s.OTel.APMServices {
		out = append(out, row.Repeated)
	}
	return out
}

// 最新 span 时间没往前走的行标成重复（照样存、照样显示）；往前走了的、不带时间的（旧版 Agent）不标；
// 窗口里没了的服务忘掉，再出现时按新读数；各集群各记各的
func TestProcessSnapshot_MarksRepeatedAPMReadings(t *testing.T) {
	r := newOrderRig()
	steps := []struct {
		snap *cluster.ClusterSnapshot
		want []bool
	}{
		{apmSnap("cluster-a", 1, 100, 0), []bool{false, false}},
		{apmSnap("cluster-a", 2, 100, 0), []bool{true, false}},  // gateway 没有新请求；checkout 不带时间
		{apmSnap("cluster-a", 3, 101, 0), []bool{false, false}}, // gateway 有新请求
		{apmSnap("cluster-a", 4, 99, 0), []bool{true, false}},   // 比已收到的还早：也不是新读数
		{apmSnap("cluster-b", 1, 101), []bool{false}},           // 另一个集群：各记各的
		{apmSnap("cluster-a", 5), nil},                          // gateway 不在窗口里了
		{apmSnap("cluster-a", 6, 101), []bool{false}},           // 再出现：按新读数
	}
	for i, st := range steps {
		r.send(t, st.snap)
		got := repeatedFlags(t, r, st.snap.ClusterID)
		if len(got) != len(st.want) {
			t.Fatalf("第 %d 步：%v，应为 %v", i+1, got, st.want)
		}
		for j := range got {
			if got[j] != st.want[j] {
				t.Errorf("第 %d 步：%v，应为 %v", i+1, got, st.want)
				break
			}
		}
	}
	// 时间线只收新读数：重复的行不进
	entries, _ := r.store.GetOTelTimeline("cluster-a", time.Time{})
	if n := len(entries[1].Snapshot.APMServices); n != 1 {
		t.Errorf("第 2 份进时间线的服务 %d 行，重复的那行不应进（应为 1）", n)
	}
}

// errorsSnap 一个服务（shop/gateway）的一份读数：最新 span 时间与窗口里的失败数
func errorsSnap(seq uint64, latest, errors int64) *cluster.ClusterSnapshot {
	s := orderSnap("cluster-a", "run-1", seq, int(seq)*10)
	s.OTel.APMServices = []apm.APMService{{Namespace: "shop", Name: "gateway", LatestSpanUnixNano: latest, SpanCount: 20, ErrorCount: errors}}
	return s
}

// 新的失败：新读数里窗口失败数比上一次读到的多才认；数没变、变少、同一批请求再读到、上一次没读到（刚启动、服务刚出现）都不认
func TestProcessSnapshot_MarksNewErrors(t *testing.T) {
	r := newOrderRig()
	steps := []struct {
		snap *cluster.ClusterSnapshot
		want bool
	}{
		{errorsSnap(1, 100, 3), false}, // 第一次读到：不知道此前有几个，不认
		{errorsSnap(2, 100, 3), false}, // 同一批请求
		{errorsSnap(3, 101, 3), false}, // 有新请求，失败数没变（新的是成功）
		{errorsSnap(4, 102, 4), true},  // 新的失败
		{errorsSnap(5, 102, 3), false}, // 同一批请求、旧的失败移出窗口
		{errorsSnap(6, 103, 4), true},  // 比上一次（已移出一个之后）多：新的失败
		{errorsSnap(7, 104, 2), false}, // 旧的移出比新进来的多
		{errorsSnap(8, 0, 5), true},    // 不带时间的行（旧版 Agent）：失败数多了照样认
		{errorsSnap(9, 0, 5), false},   // 不带时间、数没变
	}
	for i, st := range steps {
		r.send(t, st.snap)
		s, _ := r.store.GetSnapshot("cluster-a")
		if got := s.OTel.APMServices[0].NewErrors; got != st.want {
			t.Errorf("第 %d 步：NewErrors=%v，应为 %v", i+1, got, st.want)
		}
	}
	// 主控重启（新的接收状态）：第一份读数不认新的失败
	r2 := newOrderRig()
	r2.send(t, errorsSnap(10, 105, 9))
	if s, _ := r2.store.GetSnapshot("cluster-a"); s.OTel.APMServices[0].NewErrors {
		t.Error("重启后第一份读数不应认成新的失败")
	}
}

// 没有新的慢请求的行标出来：最近一个慢请求与上一次读到的是同一个（不管有没有新来的快请求）；有新的慢请求、
// 不带慢请求时间（旧版 Agent、窗口里没有慢请求）、服务离开过窗口的都不标
func TestProcessSnapshot_MarksSlowRepeated(t *testing.T) {
	slowSnap := func(seq uint64, latest, slow int64) *cluster.ClusterSnapshot {
		s := orderSnap("cluster-a", "run-1", seq, int(seq)*10)
		if latest > 0 {
			s.OTel.APMServices = []apm.APMService{{Namespace: "shop", Name: "gateway", LatestSpanUnixNano: latest, LatestSlowUnixNano: slow, SpanCount: 20}}
		}
		return s
	}
	r := newOrderRig()
	for i, st := range []struct {
		snap *cluster.ClusterSnapshot
		want bool
	}{
		{slowSnap(1, 100, 100), false}, // 第一次读到
		{slowSnap(2, 101, 100), true},  // 新来的是快请求
		{slowSnap(3, 101, 100), true},  // 没有新请求
		{slowSnap(4, 102, 102), false}, // 又慢了一次
		{slowSnap(5, 103, 0), false},   // 慢请求移出了窗口
		{slowSnap(6, 104, 104), false}, // 再慢
		{slowSnap(7, 0, 0), false},     // 服务不在窗口里了
		{slowSnap(8, 104, 104), false}, // 再出现：按新读数
	} {
		r.send(t, st.snap)
		s, _ := r.store.GetSnapshot("cluster-a")
		got := len(s.OTel.APMServices) == 1 && s.OTel.APMServices[0].SlowRepeated
		if got != st.want {
			t.Errorf("第 %d 步：没有新的慢请求 = %v，应为 %v", i+1, got, st.want)
		}
	}
}
