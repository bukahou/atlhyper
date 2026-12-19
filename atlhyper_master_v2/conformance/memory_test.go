package conformance

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func snapWith(r *apm.ConformanceReport) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Conformance: r}}
}

// 写入：带完整结果的那份记下；读出：之后只带时刻与摘要的快照补成记下的完整结果（时刻跟着更新）
func TestMemory_FullThenHeader(t *testing.T) {
	m := NewReportMemory()
	full := fullReport(baseService())
	s1 := snapWith(full)
	m.EnrichSnapshot("cluster-a", s1)
	if !s1.OTel.Conformance.Full || len(s1.OTel.Conformance.Services) != 1 {
		t.Fatalf("带完整结果的原样留下：%+v", s1.OTel.Conformance)
	}

	later := checkedAt.Add(10 * time.Minute)
	s2 := snapWith(&apm.ConformanceReport{CheckedAt: later, WindowMinutes: 15, Digest: full.Digest})
	m.EnrichSnapshot("cluster-a", s2)
	got := s2.OTel.Conformance
	if !got.Full || len(got.Services) != 1 || !got.CheckedAt.Equal(later) {
		t.Errorf("只带摘要：补成完整结果、时刻更新：%+v", got)
	}
	if !full.CheckedAt.Equal(checkedAt) {
		t.Error("记下的那一份被改了（已进 DataHub 的快照共用它）")
	}
	// 别的集群不串
	s3 := snapWith(&apm.ConformanceReport{CheckedAt: later, WindowMinutes: 15, Digest: full.Digest})
	m.EnrichSnapshot("cluster-b", s3)
	if s3.OTel.Conformance.Full {
		t.Error("别的集群没有记下的结果")
	}
}

// 摘要对不上（带完整结果的那一份没送到）：沿用记下的，时刻不动
func TestMemory_DigestMismatchKeepsOld(t *testing.T) {
	m := NewReportMemory()
	full := fullReport(baseService())
	m.EnrichSnapshot("cluster-a", snapWith(full))
	s := snapWith(&apm.ConformanceReport{CheckedAt: checkedAt.Add(time.Hour), WindowMinutes: 15, Digest: "other"})
	m.EnrichSnapshot("cluster-a", s)
	if !s.OTel.Conformance.Full || !s.OTel.Conformance.CheckedAt.Equal(checkedAt) {
		t.Errorf("%+v", s.OTel.Conformance)
	}
}

// 主控重启后（没有记下的）只带摘要：还没到（pending），不是不支持
func TestMemory_RestartHeaderIsPending(t *testing.T) {
	m := NewReportMemory()
	s := snapWith(&apm.ConformanceReport{CheckedAt: checkedAt, WindowMinutes: 15, Digest: "abc"})
	m.EnrichSnapshot("cluster-a", s)
	if v := ServiceView(s.OTel, "shop", "checkout", nil, true, nil); v.Status != "pending" {
		t.Errorf("状态 = %s", v.Status)
	}
}

// 换成旧版 Agent（快照不带体检）：忘掉记下的，不再拿旧结果冒充
func TestMemory_OldAgentForgets(t *testing.T) {
	m := NewReportMemory()
	full := fullReport(baseService())
	m.EnrichSnapshot("cluster-a", snapWith(full))
	old := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	m.EnrichSnapshot("cluster-a", old)
	if old.OTel.Conformance != nil {
		t.Fatal("旧版 Agent 的快照不补")
	}
	s := snapWith(&apm.ConformanceReport{CheckedAt: checkedAt, WindowMinutes: 15, Digest: full.Digest})
	m.EnrichSnapshot("cluster-a", s)
	if s.OTel.Conformance.Full {
		t.Error("忘掉之后不再补")
	}
	// 没有 OTel 的快照不动
	m.EnrichSnapshot("cluster-a", &cluster.ClusterSnapshot{})
}
