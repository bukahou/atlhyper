package actions

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func autonomyForTest(t *testing.T, mode string) (*AutonomyService, *database.DB) {
	t.Helper()
	db := dbForTest(t)
	ctx := context.Background()
	if mode != "" {
		if err := db.AIRoleBudget.Upsert(ctx, &database.AIRoleBudget{Role: analysisRole, AutoTriggerMode: mode, AutoTriggerMinSeverity: "high"}); err != nil {
			t.Fatal(err)
		}
	}
	s := NewAutonomyService(db.AIAutonomy, db.AIRoleBudget, model.AutonomyLimits{MaxRounds: 8, MaxToolsPerRound: 5, ToolTimeoutSeconds: 30, ChatMinLevel: 1})
	s.now = func() time.Time { return time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC) }
	return s, db
}

func level(n int) *int { return &n }

func TestAutonomy_DefaultLevelFromTriggerMode(t *testing.T) {
	for mode, want := range map[string]int{"manual": 0, "auto": 1, "schedule": 1} {
		s, _ := autonomyForTest(t, mode)
		a, err := s.GetAutonomy(context.Background())
		if err != nil || a.Level != want || a.TriggerMode != mode {
			t.Errorf("%s：期望 %d 档，实际 %+v %v", mode, want, a, err)
		}
		if a.Limits.MaxTargetsPerRun != 1 || a.Limits.WatchMinutes != 10 || a.Limits.MaxRounds != 8 || a.Limits.ToolTimeoutSeconds != 30 || a.UpdatedAt != "" {
			t.Errorf("限制：%+v", a)
		}
	}
}

func TestAutonomy_SetLevelsKeepsOneSource(t *testing.T) {
	ctx := context.Background()
	s, db := autonomyForTest(t, "schedule")
	if a, err := s.SetAutonomy(ctx, model.AutonomyUpdate{Level: level(2)}, "alice"); err != nil || a.Level != 2 || a.TriggerMode != "schedule" || a.UpdatedBy != "alice" {
		t.Fatalf("2 档保留定时：%+v %v", a, err)
	}
	if a, err := s.SetAutonomy(ctx, model.AutonomyUpdate{Level: level(0)}, "alice"); err != nil || a.Level != 0 || a.TriggerMode != "manual" {
		t.Fatalf("0 档把触发方式写成手动：%+v %v", a, err)
	}
	if b, _ := db.AIRoleBudget.Get(ctx, analysisRole); b.AutoTriggerMinSeverity != "high" {
		t.Errorf("只改触发方式，不动其它：%+v", b)
	}
	if a, err := s.SetAutonomy(ctx, model.AutonomyUpdate{Level: level(1)}, "alice"); err != nil || a.Level != 1 || a.TriggerMode != "auto" {
		t.Fatalf("从手动回到 1 档改成自动：%+v %v", a, err)
	}
	rule := model.AutonomyRule{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}, Namespaces: []string{"web"}}
	a, err := s.SetAutonomy(ctx, model.AutonomyUpdate{Level: level(3), Allowlist: []model.AutonomyRule{rule}}, "alice")
	if err != nil || a.Level != 3 || len(a.Allowlist) != 1 {
		t.Fatalf("3 档：%+v %v", a, err)
	}
	p, _ := s.PlanPolicy(ctx)
	restart := model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "web", Name: "api"}}
	if !p.Propose || !p.AutoApproves(restart) {
		t.Errorf("白名单里的重启应可自己执行：%+v", p)
	}
	restart.Target.Namespace = "data"
	if p.AutoApproves(restart) {
		t.Error("别的命名空间不在白名单里")
	}
}

func TestAutonomy_Invalid(t *testing.T) {
	s, _ := autonomyForTest(t, "auto")
	cases := []model.AutonomyUpdate{
		{},
		{Level: level(4)},
		{Level: level(3)},
		{Level: level(2), Allowlist: []model.AutonomyRule{{Change: "delete", TargetKinds: []string{"Deployment"}}}},
		{Level: level(2), Allowlist: []model.AutonomyRule{{Change: model.ChangeScale, TargetKinds: []string{"DaemonSet"}}}},
		{Level: level(2), Allowlist: []model.AutonomyRule{{Change: model.ChangeRestart, TargetKinds: []string{"ReplicaSet"}}}},
		{Level: level(2), Allowlist: []model.AutonomyRule{{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}, Namespaces: []string{"Bad_NS"}}}},
	}
	for i, c := range cases {
		if _, err := s.SetAutonomy(context.Background(), c, "alice"); !errors.Is(err, model.ErrAutonomyInvalid) {
			t.Errorf("第 %d 个应不合格：%v", i, err)
		}
	}
}

func TestAutonomy_NoAnalysisRole(t *testing.T) {
	s, db := autonomyForTest(t, "")
	if _, err := db.Conn.Exec(`DELETE FROM ai_role_budget WHERE role = ?`, analysisRole); err != nil {
		t.Fatal(err)
	}
	if a, err := s.GetAutonomy(context.Background()); err != nil || a.Level != 1 {
		t.Errorf("没设置深度分析时按自动（与后台触发的缺省一致）：%+v %v", a, err)
	}
	if _, err := s.SetAutonomy(context.Background(), model.AutonomyUpdate{Level: level(2)}, "alice"); !errors.Is(err, model.ErrAnalysisNotConfigured) {
		t.Errorf("没设置深度分析时不能改档位：%v", err)
	}
	if a, _ := db.AIAutonomy.Get(context.Background()); !a.UpdatedAt.IsZero() {
		t.Errorf("什么都不写：%+v", a)
	}
}

// 改触发方式后档位是几：手动一律 0；自动 / 定时由两个开关推出（预算弹窗据此写明档位会不会变）
func TestAutonomy_LevelWhenTriggerChanges(t *testing.T) {
	ctx := context.Background()
	s, _ := autonomyForTest(t, "auto")
	if _, err := s.SetAutonomy(ctx, model.AutonomyUpdate{Level: level(2)}, "alice"); err != nil {
		t.Fatal(err)
	}
	a, err := s.GetAutonomy(ctx)
	if err != nil || a.Level != 2 || a.LevelWhenManual != 0 || a.LevelWhenAuto != 2 {
		t.Errorf("2 档时：现在 %d、改成手动 %d、改成自动 %d %v", a.Level, a.LevelWhenManual, a.LevelWhenAuto, err)
	}
}

// 设置页拿到一律不自动动手的命名空间：系统的、AtlHyper 按约定叫的，加上主控实际所在的；已被约定盖住的不重复列
func TestAutonomy_ProtectedNamespaces(t *testing.T) {
	db := dbForTest(t)
	s := NewAutonomyService(db.AIAutonomy, db.AIRoleBudget, model.AutonomyLimits{})
	for own, want := range map[string][]string{
		"":             {"kube-*", "atlhyper", "atlhyper-*"},
		"atlhyper-dev": {"kube-*", "atlhyper", "atlhyper-*"},
		"monitoring":   {"kube-*", "atlhyper", "atlhyper-*", "monitoring"},
	} {
		s.SetOwnNamespace(own)
		a, err := s.GetAutonomy(context.Background())
		if err != nil || !slices.Equal(a.ProtectedNamespaces, want) {
			t.Errorf("主控在 %q：%v %v，期望 %v", own, a.ProtectedNamespaces, err, want)
		}
	}
	p := model.ProtectedNamespacesWith("monitoring")
	for ns, want := range map[string]bool{"kube-system": true, "kube-public": true, "kube-node-lease": true, "kubeflow": false, "shop": false, "": false, "monitoring": true, "atlhyperx": false} {
		if p.Contains(ns) != want {
			t.Errorf("%q 应为 %v", ns, want)
		}
	}
}
