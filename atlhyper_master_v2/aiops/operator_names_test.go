package aiops

import (
	"reflect"
	"testing"
)

// 换写法的是每一处「谁」，别的不动，原来那一份也不动（可能来自共享缓存）
func TestWithOperatorNames(t *testing.T) {
	name := func(recorded string) string {
		if recorded == "#7" {
			return "lin@example.com"
		}
		return recorded
	}
	build := func() *IncidentDetail {
		return &IncidentDetail{Incident: Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "#7", Awaiting: true}, PlanRecovery: &IncidentPlanRecovery{Plans: 2, ApprovedBy: []string{"#7", "bob"}}},
			TimelineView: []IncidentTimelineItem{{Kind: "handed_off", Actor: "bob", Target: "#7", Note: "#7"}, {Kind: "claimed", Actor: "#7"}},
			NewUsual:     &IncidentNewUsual{AcceptedBy: "#7", UndoneBy: "#7"}}
	}
	d := build()
	got := d.WithOperatorNames(name)
	if got.Owner.Name != "lin@example.com" || !got.Owner.Awaiting || got.Owner.UserID != 7 || !reflect.DeepEqual(got.PlanRecovery.ApprovedBy, []string{"lin@example.com", "bob"}) || got.PlanRecovery.Plans != 2 {
		t.Errorf("处理人与批准的人：%+v %+v", got.Owner, got.PlanRecovery)
	}
	if v := got.TimelineView; v[0].Actor != "bob" || v[0].Target != "lin@example.com" || v[0].Note != "#7" || v[1].Actor != "lin@example.com" {
		t.Errorf("时间线：%+v", v)
	}
	if n := got.NewUsual; n.AcceptedBy != "lin@example.com" || n.UndoneBy != "lin@example.com" {
		t.Errorf("认作新的平时：%+v", n)
	}
	if !reflect.DeepEqual(d, build()) {
		t.Error("改了原来那一份")
	}
	if none := (&IncidentDetail{}).WithOperatorNames(name); none.Owner != nil || none.NewUsual != nil || none.PlanRecovery != nil {
		t.Errorf("没有的还是没有：%+v", none)
	}
}
