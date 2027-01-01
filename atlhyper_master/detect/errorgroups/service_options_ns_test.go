package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

func sameNameTwoNamespacesAgent(from, to time.Time) *fakeAgent {
	a := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop-a", ErrorType: "Timeout", Operation: "POST /pay"}
	b := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop-b", ErrorType: "Timeout", Operation: "POST /pay"}
	c := apm.ErrorGroupKey{Service: "catalog", Namespace: "shop-a", ErrorType: "NotFound", Operation: "GET /items"}
	return &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		groups := []apm.ErrorGroupStat{stat(a, 40, from), stat(b, 9, from), stat(c, 7, from)}
		if p.Service != "" {
			kept := []apm.ErrorGroupStat{}
			for _, g := range groups {
				if g.Service == p.Service {
					kept = append(kept, g)
				}
			}
			groups = kept
		}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, Groups: groups}
	}}
}

// 「服务」下拉按（命名空间，服务名）：同名服务在两个命名空间里各一项，标出靠命名空间分开；按命名空间筛时只剩那一个
func TestList_ServiceOptionsByNamespace(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	s, _ := newTestService(t, sameNameTwoNamespacesAgent(from, to), t0)

	l, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Services) != 3 {
		t.Fatalf("同名服务在两个命名空间里各一项：%+v", l.Services)
	}
	if o := l.Services[0]; o.Name != "checkout" || o.Namespace != "shop-a" || o.Count != 40 || o.DistinguishBy != "namespace" || o.Selected {
		t.Errorf("第一项：%+v", o)
	}
	if o := l.Services[2]; o.Name != "catalog" || o.DistinguishBy != "" {
		t.Errorf("名字唯一的不标：%+v", o)
	}

	ns := "shop-b"
	l, err = s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to, Service: "checkout", Namespace: &ns})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 1 || l.Items[0].Namespace != "shop-b" || l.Summary.Occurrences != 9 {
		t.Errorf("按命名空间筛：%d 种 %d 次", len(l.Items), l.Summary.Occurrences)
	}
	var selected []string
	for _, o := range l.Services {
		if o.Selected {
			selected = append(selected, o.Namespace+"/"+o.Name)
		}
	}
	if len(l.Services) != 3 || len(selected) != 1 || selected[0] != "shop-b/checkout" {
		t.Errorf("下拉照样列全部、选中的是那一个：%+v", l.Services)
	}
}

// 只带服务名的旧链接：几个命名空间都算（与以前一样）；下拉里多一项「不分命名空间」的标为选中（阳性对照）
func TestList_ServiceOptionsLegacyNameOnly(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	s, _ := newTestService(t, sameNameTwoNamespacesAgent(from, to), t0)
	l, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to, Service: "checkout"})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 2 || l.Summary.Occurrences != 49 {
		t.Errorf("只带服务名：两个命名空间都算：%d 种 %d 次", len(l.Items), l.Summary.Occurrences)
	}
	var sel []int
	for i, o := range l.Services {
		if o.Selected {
			sel = append(sel, i)
		}
	}
	if len(sel) != 1 || !l.Services[sel[0]].AnyNamespace || l.Services[sel[0]].Count != 49 {
		t.Errorf("不分命名空间的那一项：%+v", l.Services)
	}

	// 只有一个命名空间时就选中它，不另加
	l, _ = s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to, Service: "catalog"})
	for _, o := range l.Services {
		if o.AnyNamespace || (o.Selected && (o.Name != "catalog" || o.Namespace != "shop-a")) {
			t.Errorf("只有一个命名空间：%+v", l.Services)
		}
	}
}
