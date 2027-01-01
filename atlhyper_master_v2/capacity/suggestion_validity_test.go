package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var catalogWorkload = model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "catalog"}

// lowerSuggestionService 两个 Pod 的 catalog，内存申请多了：算一次，得到一条调低申请的建议
func lowerSuggestionService(t *testing.T) (*Service, *memRepo, *fakePlans) {
	t.Helper()
	a := use("shop", "catalog-7d9f-aaaaa", "app", .15, 300, "2026-11-24T00:00:00Z")
	b := a
	b.Pod = "catalog-7d9f-bbbbb"
	plans := &fakePlans{}
	s, repo := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{}, usage: []metrics.ContainerUsage{a, b}}, plans)
	if err := s.Refresh(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Rightsizing(context.Background(), "c1")
	if err != nil || len(rs.Items) != 1 || rs.Items[0].Suggestion == nil || rs.Items[0].Suggestion.Code != model.SuggestLowerRequest || rs.Items[0].Pods != 2 {
		t.Fatalf("准备：%+v %v", rs, err)
	}
	if rs.SuggestionsUnavailable != nil {
		t.Fatalf("刚算完的建议可用：%+v", rs.SuggestionsUnavailable)
	}
	return s, repo, plans
}

func catalogDeployment(snap *cluster.ClusterSnapshot) *cluster.Deployment {
	for i := range snap.Deployments {
		if d := &snap.Deployments[i]; d.Summary.Namespace == "shop" && d.Summary.Name == "catalog" {
			return d
		}
	}
	return nil
}

// 缓存的建议失效（改版前的记录、过了有效期、计算时刻晚于现在、参数变了）：列表不给建议、给原因码；提案器收不到
func TestProposePlan_StaleCacheNotForwarded(t *testing.T) {
	cases := []struct {
		name  string
		setup func(s *Service, repo *memRepo, at time.Time)
		code  string
	}{
		{"没有版本的旧记录", func(s *Service, repo *memRepo, _ time.Time) {
			row := repo.rows[repo.k("c1", kindRightsizing, rightsizingKey)]
			var m map[string]any
			_ = json.Unmarshal([]byte(row.ResultJSON), &m)
			delete(m, "version")
			b, _ := json.Marshal(m)
			row.ResultJSON = string(b)
		}, model.RightsizingOutdated},
		{"过了两个计算间隔", func(s *Service, _ *memRepo, at time.Time) {
			s.now = func() time.Time { return at.Add(2 * s.cfg.RefreshEvery) }
		}, model.RightsizingExpired},
		{"恰好到期", func(s *Service, _ *memRepo, at time.Time) {
			s.now = func() time.Time { return at.Add(s.cfg.RefreshEvery) }
		}, model.RightsizingExpired},
		{"计算时刻比现在晚 1 秒", func(s *Service, _ *memRepo, at time.Time) {
			s.now = func() time.Time { return at.Add(-time.Second) }
		}, model.RightsizingClockAhead},
		{"统计参数变了", func(s *Service, _ *memRepo, _ time.Time) {
			s.cfg.Params.UsageWindowDays++
		}, model.RightsizingParamsChanged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, plans := lowerSuggestionService(t)
			tc.setup(s, repo, s.now())
			rs, err := s.Rightsizing(context.Background(), "c1")
			if err != nil || rs.SuggestionsUnavailable == nil || rs.SuggestionsUnavailable.Code != tc.code {
				t.Fatalf("列表给原因码 %s：%+v %v", tc.code, rs.SuggestionsUnavailable, err)
			}
			if it := rs.Items[0]; it.Suggestion != nil || it.Planable || it.Verdict != model.RightsizeOver {
				t.Errorf("失效时不给建议、不能生成方案，判断照旧：%+v", it)
			}
			if _, err := s.ProposePlan(context.Background(), "c1", catalogWorkload, "alice"); !errors.Is(err, model.ErrCapacityStale) || plans.got != nil {
				t.Errorf("提案器收不到、错误是「建议已过时」（不是「没有这一项」）：%v %+v", err, plans.got)
			}
		})
	}
}

// 调低申请提交时按当前快照再核对：容器申请改了、Pod 数变了、快照没有、对象或容器不在了，都不转交
func TestProposePlan_LowerRechecksSnapshot(t *testing.T) {
	cases := []struct {
		name  string
		setup func(s *Service)
		want  error
	}{
		{"容器内存申请改成 2Gi", func(s *Service) {
			catalogDeployment(s.snaps.(fakeSnap).snap).Template.Containers[0].Requests["memory"] = "2Gi"
		}, model.ErrCapacityStale},
		{"Pod 数变了", func(s *Service) {
			snap := s.snaps.(fakeSnap).snap
			snap.Pods = snap.Pods[1:]
		}, model.ErrCapacityStale},
		{"快照为空", func(s *Service) { s.snaps = fakeSnap{} }, model.ErrCapacityNoSnapshot},
		{"工作负载不在了", func(s *Service) {
			snap := s.snaps.(fakeSnap).snap
			catalogDeployment(snap).Summary.Name = "catalog-renamed"
		}, model.ErrCapacityTargetMissing},
		{"容器不在了", func(s *Service) {
			catalogDeployment(s.snaps.(fakeSnap).snap).Template.Containers[0].Name = "sidecar"
		}, model.ErrCapacityTargetMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _, plans := lowerSuggestionService(t)
			tc.setup(s)
			if _, err := s.ProposePlan(context.Background(), "c1", catalogWorkload, "alice"); !errors.Is(err, tc.want) || plans.got != nil {
				t.Errorf("want %v、提案器收不到：%v %+v", tc.want, err, plans.got)
			}
		})
	}
}

// 阳性对照：刚算完、到期前 1 秒、内存申请写法不同但数值相同，照常转交；失效后重算一次即恢复
func TestProposePlan_FreshSuggestionForwarded(t *testing.T) {
	for _, name := range []string{"刚算完", "到期前 1 秒", "申请换了写法、数值相同"} {
		t.Run(name, func(t *testing.T) {
			s, _, plans := lowerSuggestionService(t)
			at := s.now()
			switch name {
			case "到期前 1 秒":
				s.now = func() time.Time { return at.Add(s.cfg.RefreshEvery - time.Second) }
			case "申请换了写法、数值相同":
				catalogDeployment(s.snaps.(fakeSnap).snap).Template.Containers[0].Requests["memory"] = "1024Mi"
			}
			if _, err := s.ProposePlan(context.Background(), "c1", catalogWorkload, "alice"); err != nil || plans.got == nil || plans.got.Requests["memory"] != "448Mi" {
				t.Errorf("照常转交：%v %+v", err, plans.got)
			}
		})
	}
	t.Run("过期后重算即恢复", func(t *testing.T) {
		s, _, plans := lowerSuggestionService(t)
		later := s.now().Add(2 * s.cfg.RefreshEvery)
		s.now = func() time.Time { return later }
		if _, err := s.ProposePlan(context.Background(), "c1", catalogWorkload, "alice"); !errors.Is(err, model.ErrCapacityStale) {
			t.Fatalf("过期：%v", err)
		}
		if err := s.Refresh(context.Background(), "c1"); err != nil {
			t.Fatal(err)
		}
		rs, _ := s.Rightsizing(context.Background(), "c1")
		if rs.SuggestionsUnavailable != nil || rs.Items[0].Suggestion == nil {
			t.Fatalf("重算后建议恢复：%+v", rs)
		}
		if _, err := s.ProposePlan(context.Background(), "c1", catalogWorkload, "alice"); err != nil || plans.got == nil {
			t.Errorf("重算后照常转交：%v", err)
		}
	})
}

// 调高也按当前快照核对原值：上限已被改过时不转交（按旧值算的「调高」可能比现在还低）；没改时照常（阳性对照见 TestProposePlan_WorkloadKinds）
func TestProposePlan_RaiseRechecksFrom(t *testing.T) {
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{}, usage: []metrics.ContainerUsage{use("data", "db-0", "db", 0.12, 498, "2026-11-24T00:00:00Z")}}, &fakePlans{})
	if err := s.Refresh(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	s.snaps.(fakeSnap).snap.StatefulSets[0].Template.Containers[0].Limits["memory"] = "2Gi"
	plans := s.plans.(*fakePlans)
	if _, err := s.ProposePlan(context.Background(), "c1", model.CapacityWorkload{Kind: "StatefulSet", Namespace: "data", Name: "db"}, "alice"); !errors.Is(err, model.ErrCapacityStale) || plans.got != nil {
		t.Errorf("上限已改：%v %+v", err, plans.got)
	}
}

// 概览的「多申请的」合计是上一次计算的读数（与表里的判断同一次）：建议失效时照旧给，不显示成「没有」
func TestForecasts_OverRequestedKeptWhenSuggestionsStale(t *testing.T) {
	s, _, _ := lowerSuggestionService(t)
	fresh, err := s.Forecasts(context.Background(), "c1")
	if err != nil || fresh.Summary.OverRequested.Services != 1 || fresh.Summary.OverRequested.Bytes == 0 {
		t.Fatalf("准备：%+v %v", fresh.Summary.OverRequested, err)
	}
	at := s.now()
	s.now = func() time.Time { return at.Add(s.cfg.RefreshEvery) }
	stale, err := s.Forecasts(context.Background(), "c1")
	if err != nil || stale.Summary.OverRequested != fresh.Summary.OverRequested {
		t.Errorf("失效后合计照旧：%+v %v", stale.Summary.OverRequested, err)
	}
}

// 调低申请只有估算（这里是旧版 Agent 的读数、没带按小时的样本情况）：生成方案被拒、原因是 ErrCapacityLowerUnproven，提案器收不到
func TestProposePlan_LowerUnprovenNotForwarded(t *testing.T) {
	a := use("shop", "catalog-7d9f-aaaaa", "app", .15, 300, "2026-11-24T00:00:00Z")
	a.Sampled = nil
	b := a
	b.Pod = "catalog-7d9f-bbbbb"
	plans := &fakePlans{}
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{}, usage: []metrics.ContainerUsage{a, b}}, plans)
	if err := s.Refresh(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Rightsizing(context.Background(), "c1")
	if err != nil || len(rs.Items) != 1 || rs.Items[0].Suggestion != nil || rs.Items[0].LowerHeld == nil || rs.Items[0].Planable {
		t.Fatalf("只有估算：%+v %v", rs, err)
	}
	if _, err := s.ProposePlan(context.Background(), "c1", catalogWorkload, "alice"); !errors.Is(err, model.ErrCapacityLowerUnproven) || plans.got != nil {
		t.Fatalf("生成方案：%v，提案器收到 %+v", err, plans.got)
	}
}
