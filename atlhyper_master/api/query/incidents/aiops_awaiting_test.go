package incidents

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 转交给了某人、对方还没点「我来处理」：处理人一栏是「已指派，等待接手」，不说有人认领；接手后（或改版前的旧行）照旧是有人认领
func TestWithOwners_AwaitingHandoff(t *testing.T) {
	q := &AIOpsQuery{Owners: &fakeOwners{m: map[string]*database.IncidentOwner{
		"a": {IncidentID: "a", UserID: 2, Name: "bob", Awaiting: true},
		"b": {IncidentID: "b", UserID: 2, Name: "bob"},
	}}}
	list := []*aiops.Incident{{ID: "a", State: aiops.StateIncident}, {ID: "b", State: aiops.StateIncident}}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	if list[0].OwnerStatus != aiops.OwnerAwaiting || list[0].Owner == nil || !list[0].Owner.Awaiting || list[0].Owner.Name != "bob" {
		t.Errorf("等待接手：%q %+v", list[0].OwnerStatus, list[0].Owner)
	}
	if list[1].OwnerStatus != aiops.OwnerClaimed || list[1].Owner.Awaiting {
		t.Errorf("已接手：%q %+v", list[1].OwnerStatus, list[1].Owner)
	}
	if list[0].WaitingSeconds != nil {
		t.Error("等待接手不给「通知发出去多久」（那是没人认领时的）")
	}
}
