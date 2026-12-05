package query

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 每条变更带来源：快照比对记下的照记录；早于记来源的按详情补（HPA）或认不出；指令与方案都是 AtlHyper
func TestListChanges_Origin(t *testing.T) {
	events, commands, users := changeFixture()
	events.rows[0].Detail = `{"replicas":{"from":3,"to":5},"scaledBy":"hpa"}` // 旧记录：没有 origin
	events.rows[1].Origin = changes.OriginArgoCD
	got, err := NewChangeQuery(events, commands, users).ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"e2": changes.OriginHPA, "e1": changes.OriginArgoCD, "cmd:c-1": changes.OriginAtlHyper, "cmd:c-0": changes.OriginAtlHyper}
	for _, it := range got.Items {
		if it.Origin != want[it.ID] {
			t.Errorf("%s 的来源 %q，期望 %q", it.ID, it.Origin, want[it.ID])
		}
	}
}

// 同一次操作只出一行：快照比对认出是哪条指令造成的，那条指令不再另列；操作人取指令的下发人（有权看时）
func TestListChanges_AbsorbedCommandIsOneRow(t *testing.T) {
	events, commands, users := changeFixture()
	events.rows[0].Origin, events.rows[0].CommandID = changes.OriginAtlHyper, "c-1"
	commands.byID = map[string]*database.CommandHistory{"c-1": commands.rows[0]}
	q := NewChangeQuery(events, commands, users)
	got, _ := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 10, WithActor: true})
	if ids := itemIDs(got); ids != "e2 e1 cmd:c-0" || got.Total != 3 {
		t.Fatalf("指令 c-1 应并进 e2：%s total %d", ids, got.Total)
	}
	if got.Items[0].Actor != "ops-lead" {
		t.Errorf("并进来的操作人：%+v", got.Items[0])
	}
	got, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 10})
	if got.Items[0].Actor != "" {
		t.Errorf("无权看操作人：%+v", got.Items[0])
	}
}

// 翻页：时间窗固定时按 offset 往前取；还有更早的时给 nextOffset
func TestListChanges_Offset(t *testing.T) {
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 3}
	first, _ := q.ListChanges(context.Background(), in)
	if itemIDs(first) != "e2 cmd:c-1 e1" || first.NextOffset == nil || *first.NextOffset != 3 {
		t.Fatalf("第一页 %s next %v", itemIDs(first), first.NextOffset)
	}
	if events.got.Limit != 3 || commands.got.Limit != 3 {
		t.Errorf("每个来源取 offset+limit 条：%d %d", events.got.Limit, commands.got.Limit)
	}
	in.Offset = 3
	second, _ := q.ListChanges(context.Background(), in)
	if itemIDs(second) != "cmd:c-0" || second.NextOffset != nil {
		t.Errorf("第二页 %s next %v", itemIDs(second), second.NextOffset)
	}
	if events.got.Limit != 6 {
		t.Errorf("第二页每个来源取 6 条：%d", events.got.Limit)
	}
}

// 按命名空间、来源筛：命名空间交给变更表与指令历史；来源不含 atlhyper 时不读指令、方案与设置；含 unknown 时把早于记来源的记录（空串）也算上
func TestListChanges_NamespaceAndOriginFilters(t *testing.T) {
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	_, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 5, Namespace: "shop"})
	if events.got.Namespace != "shop" || commands.got.TargetNamespace != "shop" {
		t.Errorf("命名空间：%+v %+v", events.got, commands.got)
	}
	commands.calls = 0
	_, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 5,
		Origins: []string{changes.OriginArgoCD, changes.OriginUnknown}})
	if commands.calls != 0 {
		t.Error("来源不含 atlhyper 时不读指令历史")
	}
	if g := events.got.Origins; len(g) != 3 || g[0] != "argocd" || g[1] != "unknown" || g[2] != "" {
		t.Errorf("来源筛选交给变更表：%q", g)
	}
}

type fakeAudit struct {
	rows []*database.AuditLog
	got  []database.AuditQueryOpts
}

// List 按筛选的语义：资源、集群（含不分集群的）、对象、时间窗（含两端），新的在前
func (f *fakeAudit) List(_ context.Context, o database.AuditQueryOpts) ([]*database.AuditLog, error) {
	f.got = append(f.got, o)
	out := []*database.AuditLog{}
	for _, r := range f.rows {
		okRes := len(o.Resources) == 0
		for _, res := range o.Resources {
			okRes = okRes || r.Resource == res
		}
		global := false
		for _, res := range o.AlsoGlobal {
			global = global || (r.Resource == res && r.ClusterID == "")
		}
		if !okRes || (o.ClusterID != "" && r.ClusterID != o.ClusterID && !global) ||
			(o.TargetName != "" && (r.Target == nil || r.Target.Name != o.TargetName)) ||
			(!o.Since.IsZero() && r.Timestamp.Before(o.Since)) || (!o.Until.IsZero() && r.Timestamp.After(o.Until)) {
			continue
		}
		out = append(out, r)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Timestamp.After(out[i].Timestamp) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	if o.Limit > 0 && len(out) > o.Limit {
		out = out[:o.Limit]
	}
	return out, nil
}

func (f *fakeAudit) Count(ctx context.Context, o database.AuditQueryOpts) (int64, error) {
	o.Limit = 0
	rows, _ := f.List(ctx, o)
	f.got = f.got[:len(f.got)-1]
	return int64(len(rows)), nil
}

func (f *fakeAudit) Create(context.Context, *database.AuditLog) error { return nil }

func auditRow(id int64, at time.Duration, resource, action, cluster, target, body string) *database.AuditLog {
	return &database.AuditLog{ID: id, Timestamp: tq.Add(at), Username: "alice", Resource: resource, Action: action, Success: true,
		ClusterID: cluster, Target: &database.AuditTarget{Kind: resource, Name: target}, RequestBody: body}
}

func settingsFixture() *fakeAudit {
	return &fakeAudit{rows: []*database.AuditLog{
		auditRow(1, -2*time.Hour, database.AuditResourceProbeTarget, "update", "c1", "shop.example.com", `{"clusterId":"c1","path":"/healthz","expect":"2xx","intervalSeconds":60,"failAfter":2}`),
		auditRow(2, 10*time.Minute, database.AuditResourceProbeTarget, "update", "c1", "shop.example.com", `{"clusterId":"c1","path":"/test","expect":"2xx","intervalSeconds":60,"failAfter":2}`),
		auditRow(3, 11*time.Minute, database.AuditResourceProbeTarget, "update", "c2", "other.example.com", `{"clusterId":"c2","path":"/"}`),
		auditRow(4, -time.Hour, database.AuditResourceAlertCondition, "create", "c1", "cond-1", `{"clusterId":"c1","name":"支付慢","threshold":500,"enabled":true}`),
		auditRow(5, 12*time.Minute, database.AuditResourceAlertCondition, "update", "c1", "cond-1", `{"clusterId":"c1","name":"支付慢","threshold":500,"enabled":false}`),
		auditRow(6, 13*time.Minute, database.AuditResourceAIAutonomy, "update", "", "", `{"level":2}`),
	}}
}

// AtlHyper 自己的设置改了也进时间线：访客只看到什么时候、哪一类、关联哪个对象；谁改的、前后的值只给有审计权限的人；
// 自定告警条件的名字访客看不到；只改了启停的写成启用 / 停用；别的集群的不列
func TestListChanges_SettingsFromAudit(t *testing.T) {
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	q.audit = settingsFixture()
	in := model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 20}
	got, err := q.ListChanges(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]model.ChangeItem{}
	for _, it := range got.Items {
		if it.Kind == changes.KindSettingChanged {
			settings[it.ID] = it
		}
	}
	if len(settings) != 3 || got.Total != 7 {
		t.Fatalf("c1 时间窗里三条设置修改：%s total %d", itemIDs(got), got.Total)
	}
	probe := settings["audit:2"]
	if probe.Origin != changes.OriginAtlHyper || probe.Actor != "" || probe.Entity.Key != "_cluster/host/shop.example.com" ||
		string(probe.Detail) != `{"host":"shop.example.com","op":"update","setting":"probe"}` {
		t.Errorf("访客看探测配置：%+v %s", probe, probe.Detail)
	}
	cond := settings["audit:5"]
	if cond.Entity.Key != "_cluster/alert_condition/cond-1" || string(cond.Detail) != `{"conditionId":"cond-1","op":"disable","setting":"alert_condition"}` {
		t.Errorf("访客看告警条件（不带名字）：%+v %s", cond.Entity, cond.Detail)
	}
	if ai := settings["audit:6"]; string(ai.Detail) != `{"op":"update","setting":"ai_autonomy"}` || ai.Entity.Key != "_cluster/setting/ai_autonomy" {
		t.Errorf("AI 档位：%+v %s", ai.Entity, ai.Detail)
	}

	in.WithAudit = true
	got, _ = q.ListChanges(context.Background(), in)
	for _, it := range got.Items {
		switch it.ID {
		case "audit:2":
			var d struct {
				Fields []model.SettingField `json:"fields"`
			}
			_ = json.Unmarshal(it.Detail, &d)
			if it.Actor != "alice" || len(d.Fields) != 1 || d.Fields[0].Key != "path" || d.Fields[0].From == nil || *d.Fields[0].From != "/healthz" || d.Fields[0].To != "/test" {
				t.Errorf("有审计权限：谁改的、前后的值 %+v %s", it, it.Detail)
			}
		case "audit:5":
			if string(it.Detail) != `{"conditionId":"cond-1","conditionName":"支付慢","fields":[{"key":"enabled","from":"true","to":"false"}],"op":"disable","setting":"alert_condition"}` {
				t.Errorf("有审计权限的告警条件：%s", it.Detail)
			}
		}
	}

	// 按对象：入口的域名
	got, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 20, EntityKey: "_cluster/host/shop.example.com"})
	if itemIDs(got) != "audit:2" {
		t.Errorf("按域名筛：%s", itemIDs(got))
	}
	// 按命名空间筛时没有设置（设置不在命名空间里）；种类只要设置时不读变更表
	events.calls = 0
	got, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 20, Kinds: []string{changes.KindSettingChanged}})
	if events.calls != 0 || len(got.Items) != 3 {
		t.Errorf("只要设置：events %d items %s", events.calls, itemIDs(got))
	}
}

func itemIDs(r *model.ChangeListResponse) string {
	ids := []string{}
	for _, it := range r.Items {
		ids = append(ids, it.ID)
	}
	return joinIDs(ids)
}

// 后台写作语言的修改也进时间线（不分集群，每个集群都列）：访客只看到哪一类、修改；有审计权限的看到前后的语言
func TestListChanges_WritingLanguageSetting(t *testing.T) {
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	q.audit = &fakeAudit{rows: []*database.AuditLog{
		auditRow(1, -time.Hour, database.AuditResourceAIWritingLanguage, "update", "", "", `{"language":"zh"}`),
		auditRow(2, 5*time.Minute, database.AuditResourceAIWritingLanguage, "update", "", "", `{"language":"ja"}`),
	}}
	in := model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 20, Kinds: []string{changes.KindSettingChanged}}
	got, err := q.ListChanges(context.Background(), in)
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("时间窗里一条：%v %s", err, itemIDs(got))
	}
	it := got.Items[0]
	if it.Entity.Key != "_cluster/setting/ai_writing_language" || string(it.Detail) != `{"op":"update","setting":"ai_writing_language"}` || it.Actor != "" {
		t.Errorf("访客：%+v %s", it.Entity, it.Detail)
	}
	in.WithAudit = true
	got, _ = q.ListChanges(context.Background(), in)
	if d := string(got.Items[0].Detail); d != `{"fields":[{"key":"language","from":"zh","to":"ja"}],"op":"update","setting":"ai_writing_language"}` || got.Items[0].Actor != "alice" {
		t.Errorf("有审计权限：%s", d)
	}
	in.WithAudit, in.EntityKey = false, "_cluster/setting/ai_writing_language"
	if got, _ = q.ListChanges(context.Background(), in); itemIDs(got) != "audit:2" {
		t.Errorf("按对象筛：%s", itemIDs(got))
	}
}
