package model

import "testing"

func TestActionPlanRedacted(t *testing.T) {
	src := &ActionPlan{ID: "p1", Source: PlanSourceInvestigation, Title: "调大内存", Rationale: "日志里反复 OOM",
		ApprovedBy: "alice", Steps: []PlanStep{{Status: PlanExecuting, Actor: "alice"}}}

	got := src.Redacted(false, false, true)
	if got.ApprovedBy != "" || got.Steps[0].Actor != "" {
		t.Errorf("看不到操作人时应去掉批准人与每步的操作人：%+v", got)
	}
	if got.Title != "" || got.Rationale != "" || !got.ReasonHidden {
		t.Errorf("看不到 AI 分析时标题与理由清空并标 reasonHidden：%+v", got)
	}
	if src.ApprovedBy != "alice" || src.Steps[0].Actor != "alice" || src.Title == "" {
		t.Error("不应改原对象")
	}

	full := src.Redacted(true, true, true)
	if full.ApprovedBy != "alice" || full.Title != "调大内存" || full.ReasonHidden {
		t.Errorf("都能看时原样：%+v", full)
	}

	// 容量页建的方案，标题与理由是规则生成的，不是 AI 写的：不裁
	manual := &ActionPlan{ID: "p2", Source: PlanSourceCapacity, Title: "按用量调整申请", Rationale: "7 天最高 120Mi"}
	if m := manual.Redacted(true, false, true); m.Title == "" || m.ReasonHidden {
		t.Errorf("手动方案不裁标题：%+v", m)
	}
}

// 抓剖析的结论含函数名：没有 profiles.read 时去掉并标锁住，剖析编号与时刻照给；原对象不动
func TestActionPlan_RedactedProfileNote(t *testing.T) {
	src := &ActionPlan{Source: PlanSourceProfileSuggestion, Result: &PlanProfileResult{ProfileID: "prof-1", CapturedAt: "2026-12-05T00:00:00Z", Kind: "goroutine",
		Note: &ProfileNote{Code: "profile.blocked_on_db", Params: map[string]any{"count": 16}}}}
	got := src.Redacted(true, true, false)
	if got.Result == nil || got.Result.Note != nil || !got.Result.Locked || got.Result.ProfileID != "prof-1" {
		t.Errorf("没有 profiles.read：%+v", got.Result)
	}
	if src.Result.Note == nil || src.Result.Locked {
		t.Error("原对象被改了")
	}
	if got := src.Redacted(true, true, true); got.Result.Note == nil || got.Result.Locked {
		t.Errorf("有权限照给：%+v", got.Result)
	}
}
