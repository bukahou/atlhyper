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
