package cogroup

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)

// groupOf 没关闭的事件现在记在哪一组；不在组里为空串
func groupOf(tr *Tracker, incidentID string) string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.groupOf[incidentID]
}

func opened(id, subject, rule string, at time.Time) Opened {
	return Opened{IncidentID: id, ClusterID: "c1", Rule: rule, Subject: subject, OpenedAt: at}
}

const probe = "detector:probe_unreachable"

// 同一条检测 120 秒内开立 3 起：归成一组；代表是最早开立的，同一时刻按主体键排序（结果可重复）
func TestObserve_ThreeWithinWindowFormGroup(t *testing.T) {
	tr := NewTracker()
	if c := tr.Observe(opened("inc-b", "_cluster/host/b.example.com", probe, t0)); c != nil {
		t.Fatalf("1 起不成组：%+v", c)
	}
	if c := tr.Observe(opened("inc-a", "_cluster/host/a.example.com", probe, t0)); c != nil {
		t.Fatalf("2 起不成组：%+v", c)
	}
	c := tr.Observe(opened("inc-c", "_cluster/host/c.example.com", probe, t0.Add(90*time.Second)))
	if c == nil || c.GroupID != "inc-a" || len(c.Assigned) != 3 {
		t.Fatalf("3 起成组，代表是同一时刻主体键最小的那一起：%+v", c)
	}
	if c.Assigned[0] != "inc-a" || c.Assigned[1] != "inc-b" || c.Assigned[2] != "inc-c" {
		t.Errorf("成员按开立先后、同一时刻按主体键：%v", c.Assigned)
	}
	for _, id := range []string{"inc-a", "inc-b", "inc-c"} {
		if g := groupOf(tr, id); g != "inc-a" {
			t.Errorf("%s 的组：%q", id, g)
		}
	}
}

// 不同的检测（另一项自带检测、另一条告警条件）、别的集群：各算各的，不成组
func TestObserve_DifferentRuleOrClusterNotGrouped(t *testing.T) {
	tr := NewTracker()
	tr.Observe(opened("inc-1", "s1", probe, t0))
	tr.Observe(opened("inc-2", "s2", "detector:cert_expiring", t0))
	tr.Observe(opened("inc-3", "s3", "condition:cond-1", t0))
	other := opened("inc-4", "s4", probe, t0)
	other.ClusterID = "c2"
	if c := tr.Observe(other); c != nil {
		t.Errorf("不同检测、不同集群不成组：%+v", c)
	}
	if c := tr.Observe(opened("inc-5", "s5", "", t0)); c != nil {
		t.Errorf("系统自己发现的（没有检测规则）不归组：%+v", c)
	}
}

// 组成之后：从代表开立起窗口内再开立的同类事件加入；窗口外的不加入（也不和别的另成一组，除非自己凑够）
func TestObserve_JoinWithinWindowOnly(t *testing.T) {
	tr := NewTracker()
	tr.Observe(opened("inc-1", "s1", probe, t0))
	tr.Observe(opened("inc-2", "s2", probe, t0))
	tr.Observe(opened("inc-3", "s3", probe, t0))
	c := tr.Observe(opened("inc-4", "s4", probe, t0.Add(110*time.Second)))
	if c == nil || c.GroupID != "inc-1" || len(c.Assigned) != 1 || c.Assigned[0] != "inc-4" {
		t.Fatalf("窗口内后来开立的加入这一组：%+v", c)
	}
	if c := tr.Observe(opened("inc-5", "s5", probe, t0.Add(121*time.Second))); c != nil {
		t.Errorf("代表开立 121 秒后才开立的不加入：%+v", c)
	}
	if g := groupOf(tr, "inc-5"); g != "" {
		t.Errorf("窗口外的不在组里：%q", g)
	}
}

// 前一起开立太早（相隔超过窗口）：不和后面两起凑成一组
func TestObserve_PairwiseWithinWindow(t *testing.T) {
	tr := NewTracker()
	tr.Observe(opened("inc-1", "s1", probe, t0))
	tr.Observe(opened("inc-2", "s2", probe, t0.Add(100*time.Second)))
	if c := tr.Observe(opened("inc-3", "s3", probe, t0.Add(130*time.Second))); c != nil {
		t.Errorf("第 1 起与第 3 起相隔超过窗口：不成组：%+v", c)
	}
	c := tr.Observe(opened("inc-4", "s4", probe, t0.Add(140*time.Second)))
	if c == nil || c.GroupID != "inc-2" || len(c.Assigned) != 3 {
		t.Errorf("第 2–4 起彼此在窗口内：成组，代表第 2 起：%+v", c)
	}
}

// 重启后从库里放回：组还在，窗口内的同类事件照样加入
func TestRestore_GroupSurvivesRestart(t *testing.T) {
	tr := NewTracker()
	rows := []Opened{opened("inc-1", "s1", probe, t0), opened("inc-2", "s2", probe, t0), opened("inc-3", "s3", probe, t0)}
	for i := range rows {
		rows[i].GroupID = "inc-1"
	}
	tr.Restore(rows)
	if g := groupOf(tr, "inc-2"); g != "inc-1" {
		t.Errorf("重启后组还在：%q", g)
	}
	c := tr.Observe(opened("inc-4", "s4", probe, t0.Add(30*time.Second)))
	if c == nil || c.GroupID != "inc-1" || len(c.Assigned) != 1 {
		t.Errorf("重启后窗口内开立的加入原来的组：%+v", c)
	}
}

// 事件关闭后不再记着它属于哪一组（组的关系在库里）
func TestRelease(t *testing.T) {
	tr := NewTracker()
	tr.Observe(opened("inc-1", "s1", probe, t0))
	tr.Observe(opened("inc-2", "s2", probe, t0))
	tr.Observe(opened("inc-3", "s3", probe, t0))
	tr.Release("inc-2")
	if g := groupOf(tr, "inc-2"); g != "" {
		t.Errorf("关闭后不再记着：%q", g)
	}
}

// 自动调查等多久：代表等到窗口结束（后来加入的也在调查里）；组里其余的不等（直接跳过）；
// 还没成组、窗口内有同类的等到它自己开立后窗口结束再定（那时它在不在组里、是不是代表都定了）；只有它自己的只等一小会儿（同一轮开立的还在路上）
func TestHold(t *testing.T) {
	tr := NewTracker()
	tr.Observe(opened("inc-1", "s1", probe, t0))
	if h := tr.Hold("inc-1"); !h.Until.Equal(t0.Add(settle)) || h.GroupID != "" {
		t.Errorf("只有它自己：等一小会儿：%+v", h)
	}
	tr.Observe(opened("inc-2", "s2", probe, t0.Add(10*time.Second)))
	if h := tr.Hold("inc-2"); !h.Until.Equal(t0.Add(10*time.Second + simultaneousLimits.window)) {
		t.Errorf("窗口内有同类、还没成组：等到它自己的窗口结束：%+v", h)
	}
	tr.Observe(opened("inc-3", "s3", probe, t0.Add(20*time.Second)))
	if h := tr.Hold("inc-1"); h.GroupID != "inc-1" || !h.Representative || !h.Until.Equal(t0.Add(simultaneousLimits.window)) {
		t.Errorf("代表：等到窗口结束：%+v", h)
	}
	if h := tr.Hold("inc-3"); h.GroupID != "inc-1" || h.Representative || !h.Until.IsZero() {
		t.Errorf("组里其余的：不等：%+v", h)
	}
	if h := tr.Hold("inc-unknown"); h.GroupID != "" || !h.Until.IsZero() {
		t.Errorf("不认识的事件：不等：%+v", h)
	}
}
