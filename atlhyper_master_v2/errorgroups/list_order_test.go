package errorgroups

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 页面的清单：服务端的在前，里面新出现的、又出现的、变多的先列；给 AI 与结论的只按次数
func TestSortItems(t *testing.T) {
	it := func(name, class, state string, count int64) model.ErrorGroupItem {
		return model.ErrorGroupItem{Fingerprint: name, Class: class, State: state, Count: count}
	}
	items := []model.ErrorGroupItem{
		it("client-new", model.ErrorClassClient, model.ErrorStateNew, 900), it("old", model.ErrorClassServer, model.ErrorStateOngoing, 500),
		it("rising", model.ErrorClassServer, model.ErrorStateRising, 60), it("known", model.ErrorClassServer, model.ErrorStateKnown, 700),
		it("new-few", model.ErrorClassServer, model.ErrorStateNew, 2), it("back", model.ErrorClassServer, model.ErrorStateBack, 70), it("new", model.ErrorClassServer, model.ErrorStateNew, 9),
	}
	names := func(fresh bool) (out []string) {
		sorted := slices.Clone(items)
		sortItems(sorted, fresh)
		for _, x := range sorted {
			out = append(out, x.Fingerprint)
		}
		return out
	}
	if got := names(true); !slices.Equal(got, []string{"new", "new-few", "back", "rising", "known", "old", "client-new"}) {
		t.Errorf("新出现的在前：%v", got)
	}
	if got := names(false); !slices.Equal(got, []string{"known", "old", "back", "rising", "new", "new-few", "client-new"}) {
		t.Errorf("只按次数：%v", got)
	}
}

// 页面要的才把新出现的提到前面；没有说的（AI 工具、结论）照旧按次数
func TestList_FreshFirst(t *testing.T) {
	to := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, Groups: []apm.ErrorGroupStat{stat(keyTimeout, 3, from.Add(10*time.Minute)), stat(keyOld, 9, from)}}
	}}
	s, r := newTestService(t, agent, to)
	old := to.Add(-72 * time.Hour)
	if err := r.UpsertGroup(context.Background(), &database.ErrorGroup{ClusterID: "c1", Fingerprint: Fingerprint(keyOld), Service: keyOld.Service, Namespace: "shop", ErrorType: keyOld.ErrorType, Operation: keyOld.Operation, FirstSeen: old, LastSeen: from}); err != nil {
		t.Fatal(err)
	}
	for fresh, first := range map[bool]string{false: Fingerprint(keyOld), true: Fingerprint(keyTimeout)} {
		l, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to, FreshFirst: fresh})
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Items) != 2 || l.Items[0].Fingerprint != first {
			t.Errorf("FreshFirst=%v：%+v", fresh, l.Items)
		}
	}
}
