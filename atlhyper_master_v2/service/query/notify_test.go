package query

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/model"
)

var notifyQueryNow = time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)

// newNotifyQueryService 接在真实 SQLite（临时文件）上的查询服务，只装配通知相关的仓库
func newNotifyQueryService(t *testing.T) (*QueryService, *database.DB) {
	t.Helper()
	if err := repo.SetEncryptionKeys("test-secret-not-real"); err != nil {
		t.Fatal(err)
	}
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())

	q := NewQueryService(QueryServiceDeps{NotifyRepos: NotifyRepos{
		Policy: db.NotifyPolicy, Alerts: db.NotifyAlert, Deliveries: db.NotifyDelivery,
		Receivers: db.NotifyReceiver, Rules: db.NotifyRule, Silences: db.NotifySilence,
	}})
	q.now = func() time.Time { return notifyQueryNow }
	return q, db
}

func seedReceiver(t *testing.T, db *database.DB, name string, enabled bool) int64 {
	t.Helper()
	receiver := &database.NotifyReceiver{Name: name, Type: "slack", Enabled: enabled,
		Slack: &database.SlackConfig{WebhookURL: "https://hooks.example.com/services/T000/B000/placeholder-not-real"}}
	if err := db.NotifyReceiver.Create(context.Background(), receiver); err != nil {
		t.Fatal(err)
	}
	return receiver.ID
}

func TestGetNotifyPolicy_Defaults(t *testing.T) {
	q, _ := newNotifyQueryService(t)
	policy, err := q.GetNotifyPolicy(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !policy.IncidentAlertsEnabled || policy.MinSeverity != "low" || policy.WarningFlapThreshold != 3 || policy.K8sEventAlertsEnabled ||
		policy.DefaultReceiverIDs == nil {
		t.Errorf("没保存过策略时应返回出厂值: %+v", policy)
	}
}

func TestListNotifySilences_FilterByState(t *testing.T) {
	q, db := newNotifyQueryService(t)
	ctx := context.Background()
	windows := map[string][2]time.Duration{
		"未开始":      {time.Hour, 2 * time.Hour},
		"生效中":      {-time.Hour, time.Hour},
		"已过期":      {-3 * time.Hour, -2 * time.Hour},
		"没开始就被撤销的": {time.Hour, -time.Minute},
	}
	for comment, window := range windows {
		silence := &database.NotifySilence{StartsAt: notifyQueryNow.Add(window[0]), EndsAt: notifyQueryNow.Add(window[1]), Comment: comment, CreatedBy: "admin"}
		if err := db.NotifySilence.Create(ctx, silence); err != nil {
			t.Fatal(err)
		}
	}

	wantByState := map[string][]string{
		"pending": {"未开始"},
		"active":  {"生效中"},
		"expired": {"已过期", "没开始就被撤销的"},
	}
	for state, wantComments := range wantByState {
		got, err := q.ListNotifySilences(ctx, state)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, item := range got {
			seen[item.Comment] = true
			if item.State != state {
				t.Errorf("state=%s 的结果里混进了 %s", state, item.State)
			}
		}
		if len(got) != len(wantComments) {
			t.Errorf("state=%s 应有 %d 条，实际 %d 条", state, len(wantComments), len(got))
		}
		for _, comment := range wantComments {
			if !seen[comment] {
				t.Errorf("state=%s 应包含「%s」", state, comment)
			}
		}
	}
	if all, _ := q.ListNotifySilences(ctx, ""); len(all) != 4 {
		t.Errorf("不带 state 应返回全部 4 条，实际 %d", len(all))
	}
}

func TestMatchNotifyRule(t *testing.T) {
	q, db := newNotifyQueryService(t)
	ctx := context.Background()
	oncall := seedReceiver(t, db, "值班频道", true)
	disabled := seedReceiver(t, db, "停用的频道", false)
	if err := db.NotifyRule.Create(ctx, &database.NotifyRule{Name: "生产高严重度", Enabled: true, ClusterIDs: []string{"prod"},
		Sources: []string{"incident"}, MinSeverity: "high", ReceiverIDs: []int64{oncall, disabled}}); err != nil {
		t.Fatal(err)
	}
	policy := database.DefaultNotifyPolicy()
	policy.MinSeverity = "medium"
	if err := db.NotifyPolicy.Save(ctx, policy); err != nil {
		t.Fatal(err)
	}

	// 命中规则：列出规则指向的全部接收人（含停用的，由 enabled 标明）
	hit, err := q.MatchNotifyRule(ctx, &model.NotifyRuleMatchRequest{ClusterID: "prod", Source: "incident", Severity: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if hit.MatchedRule == nil || hit.MatchedRule.Name != "生产高严重度" || len(hit.Receivers) != 2 || hit.BelowMinSeverity ||
		!hit.Receivers[0].Enabled || hit.Receivers[1].Enabled {
		t.Errorf("应命中规则: %+v", hit)
	}

	// 没命中：默认策略 = 全部已启用的接收人
	fallback, _ := q.MatchNotifyRule(ctx, &model.NotifyRuleMatchRequest{ClusterID: "test", Source: "incident", Severity: "high"})
	if fallback.MatchedRule != nil || len(fallback.Receivers) != 1 || fallback.Receivers[0].ID != oncall || fallback.BelowMinSeverity {
		t.Errorf("没命中规则应走默认策略: %+v", fallback)
	}

	// 默认策略下严重度不到门槛
	below, _ := q.MatchNotifyRule(ctx, &model.NotifyRuleMatchRequest{ClusterID: "test", Source: "incident", Severity: "low"})
	if below.MatchedRule != nil || !below.BelowMinSeverity || below.Receivers == nil {
		t.Errorf("严重度不到门槛应标明不会发送: %+v", below)
	}

	if _, err := q.MatchNotifyRule(ctx, &model.NotifyRuleMatchRequest{ClusterID: "prod", Source: "incident", Severity: "urgent"}); !errors.Is(err, model.ErrInvalidNotifyInput) {
		t.Errorf("严重度不合法应返回 ErrInvalidNotifyInput，实际 %v", err)
	}
}

func TestGetNotifyItems_NotFoundIsNil(t *testing.T) {
	q, _ := newNotifyQueryService(t)
	ctx := context.Background()
	if item, err := q.GetNotifyReceiver(ctx, 999); item != nil || err != nil {
		t.Errorf("不存在的接收人应返回 (nil, nil)，实际 (%v, %v)", item, err)
	}
	if item, err := q.GetNotifyRule(ctx, 999); item != nil || err != nil {
		t.Errorf("不存在的规则应返回 (nil, nil)，实际 (%v, %v)", item, err)
	}
	if item, err := q.GetNotifySilence(ctx, 999); item != nil || err != nil {
		t.Errorf("不存在的静默应返回 (nil, nil)，实际 (%v, %v)", item, err)
	}
}

func TestListNotifyDeliveries(t *testing.T) {
	q, db := newNotifyQueryService(t)
	ctx := context.Background()
	said := &aiops.IncidentWhat{Kind: aiops.WhatContainer, Reason: "OOMKilled", Services: []string{}, At: notifyQueryNow.UTC()}
	if err := db.NotifyDelivery.Create(ctx, &database.NotifyDelivery{BatchID: "b-1", Fingerprint: "incident:a", AlertTitle: "标题", What: said.JSON(),
		Kind: "firing", Status: database.NotifyDeliveryNoReceiver, CreatedAt: notifyQueryNow, UpdatedAt: notifyQueryNow}); err != nil {
		t.Fatal(err)
	}
	deliveries, total, err := q.ListNotifyDeliveries(ctx, model.NotifyDeliveryQuery{Fingerprint: "incident:a"})
	if err != nil || total != 1 || len(deliveries) != 1 || deliveries[0].Status != "no-receiver" || deliveries[0].ReceiverID != 0 {
		t.Errorf("送达记录不对: %+v total=%d (%v)", deliveries, total, err)
	}
	if !reflect.DeepEqual(deliveries[0].What, said) {
		t.Errorf("出了什么事存进去读出来不一样：%+v", deliveries[0].What)
	}
	empty, total, _ := q.ListNotifyDeliveries(ctx, model.NotifyDeliveryQuery{Status: "success"})
	if empty == nil || len(empty) != 0 || total != 0 {
		t.Errorf("没有匹配时应是空数组与 0，实际 %v / %d", empty, total)
	}
}

// 规则带上接收人的名字与类型（页面不再拿接收人清单自己对）；已删除的列进 missingReceiverIds
func TestListNotifyRules_ResolvesReceivers(t *testing.T) {
	q, db := newNotifyQueryService(t)
	ctx := context.Background()
	oncall := seedReceiver(t, db, "值班频道", true)
	if err := db.NotifyRule.Create(ctx, &database.NotifyRule{Name: "全部", Enabled: true, MinSeverity: "low", ReceiverIDs: []int64{oncall, 999}}); err != nil {
		t.Fatal(err)
	}
	rules, err := q.ListNotifyRules(ctx)
	if err != nil || len(rules) != 1 {
		t.Fatalf("%v %v", rules, err)
	}
	r := rules[0]
	if len(r.Receivers) != 1 || r.Receivers[0].Name != "值班频道" || len(r.MissingReceiverIDs) != 1 || r.MissingReceiverIDs[0] != 999 {
		t.Errorf("接收人：%+v 缺 %v", r.Receivers, r.MissingReceiverIDs)
	}
}

// 一条送达记录发出去的消息：存过的给原文，改版前的记录 stored=false，不存在的记录为 nil
func TestGetNotifyDeliveryMessage(t *testing.T) {
	q, db := newNotifyQueryService(t)
	ctx := context.Background()
	for _, batch := range []string{"b-old", "b-new"} {
		if err := db.NotifyDelivery.Create(ctx, &database.NotifyDelivery{BatchID: batch, Fingerprint: "incident:a", AlertTitle: "标题",
			Kind: "firing", Status: "pending", CreatedAt: notifyQueryNow, UpdatedAt: notifyQueryNow}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.NotifyDelivery.UpdateBatch(ctx, "b-new", []string{"incident:a"}, database.NotifyDeliveryResult{Status: "success", Attempts: 1, UpdatedAt: notifyQueryNow,
		Message: &database.NotifyDeliveryMessage{Subject: "[prod] 标题", Body: "正文", Format: "markdown"}}); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.NotifyDelivery.List(ctx, database.NotifyDeliveryQueryOpts{Limit: 10})
	for _, row := range rows {
		got, err := q.GetNotifyDeliveryMessage(ctx, row.ID)
		if err != nil || got == nil || got.ID != row.ID {
			t.Fatalf("记录 %d：%+v %v", row.ID, got, err)
		}
		if row.BatchID == "b-new" && (!got.Stored || got.Subject != "[prod] 标题" || got.Body != "正文" || got.Format != "markdown") {
			t.Errorf("存过的：%+v", got)
		}
		if row.BatchID == "b-old" && (got.Stored || got.Body != "") {
			t.Errorf("没存过的：%+v", got)
		}
	}
	if got, err := q.GetNotifyDeliveryMessage(ctx, 9999); got != nil || err != nil {
		t.Errorf("不存在：%+v %v", got, err)
	}
}
