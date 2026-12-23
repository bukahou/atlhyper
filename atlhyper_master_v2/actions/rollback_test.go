package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func rs(name, revision, image string) cluster.ReplicaSet {
	return cluster.ReplicaSet{CommonMeta: modelv3.CommonMeta{Name: name, Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}, Revision: revision, Image: image}
}

func rollback() *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeRollbackImage, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres"}
}

// 回到上一次的镜像：镜像不由模型给，从名下 ReplicaSet 里找版本号比现在低、镜像不同的最近一个；
// 执行就是换镜像；改回去就是换回现在的镜像；能进 3 档白名单
func TestPlan_RollbackImage(t *testing.T) {
	h := newHarness(t)
	snap := deploySnap(2, "512Mi")
	snap.ReplicaSets = []cluster.ReplicaSet{rs("db-1", "1", "postgres:14"), rs("db-3", "3", "postgres:16"), rs("db-2", "2", "postgres:15"), rs("db-4", "4", "postgres:16")}
	h.snaps.snap = snap
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeRollbackImage, TargetKinds: []string{"Deployment"}},
	}})
	p := h.propose(t, rollback())
	if p.Change.Image != "postgres:15" {
		t.Fatalf("上一次的镜像是版本 2 的 postgres:15（版本 3 与现在相同，跳过）：%+v", p.Change)
	}
	h.svc.wg.Wait()
	got, _ := h.svc.Get(context.Background(), p.ID)
	if got.Status != model.PlanWatching || got.Before == nil || got.Before.Kind != model.ChangeUpdateImage || got.Before.Image != "postgres:16" {
		t.Fatalf("白名单里直接执行；改回去是换回 postgres:16：%+v %+v", got, got.Before)
	}
	h.cmds.mu.Lock()
	last := h.cmds.reqs[len(h.cmds.reqs)-1]
	h.cmds.mu.Unlock()
	if last.Action != "update_image" || last.Params["image"] != "postgres:15" {
		t.Errorf("执行就是换镜像：%+v", last)
	}

	// 名下没有别的镜像：建不出来
	h2 := newHarness(t)
	h2.snaps.snap.ReplicaSets = []cluster.ReplicaSet{rs("db-1", "1", "postgres:16")}
	if _, err := h2.svc.ProposeChange(context.Background(), "c1", model.PlanSourceManual, *rollback(), "alice"); !errors.Is(err, model.ErrPlanInvalid) {
		t.Errorf("找不到上一次的镜像：%v", err)
	}
	// 只有 Deployment 有版本历史；模型不能自己给镜像
	sts := rollback()
	sts.Target.Kind = "StatefulSet"
	if err := sts.Validate(); err == nil {
		t.Error("StatefulSet 没有版本历史，要拒绝")
	}
	given := rollback()
	given.Image = "evil:latest"
	if err := given.Validate(); err == nil {
		t.Error("回滚的镜像由历史定，请求里给了要拒绝")
	}
}

// logLines 把 JSON 日志按行解开，只留 msg 等于 msg 的
func logLines(buf *bytes.Buffer, msg string) []map[string]any {
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	logger.Init(logger.Config{Format: "json", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })
	return &buf
}

// 一份报告里有一条建不出方案（回到上一次的镜像写成第二个容器 exporter）：只跳过这一条并记日志，同一份报告里别的照建
func TestPlan_ProposeFromReportSkipsUnbuildable(t *testing.T) {
	buf := captureLogs(t)
	ctx := context.Background()
	h := newHarness(t)
	snap := targetSnap()
	snap.ReplicaSets = []cluster.ReplicaSet{rs("db-1", "1", "postgres:15"), rs("db-2", "2", "postgres:16")}
	h.setSnap(snap)
	back := rollback()
	back.Container = "exporter"
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "回滚 exporter", Change: back},
		{Title: "重启 db", Change: &model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "db")}},
	}); err != nil {
		t.Fatalf("一条建不出不影响整份报告：%v", err)
	}
	list, err := plansIn(h.svc, ctx, "c1", "inc-1")
	if err != nil || len(list) != 1 || list[0].Change.Kind != model.ChangeRestart || list[0].Title != "重启 db" {
		t.Fatalf("回滚 exporter 跳过、重启 db 照建：%+v %v", list, err)
	}
	lines := logLines(buf, "分析建议没能建成方案，跳过这一条")
	if len(lines) != 1 {
		t.Fatalf("跳过的那条记一笔日志：%s", buf.String())
	}
	m := lines[0]
	if m["incident"] != "inc-1" || m["title"] != "回滚 exporter" || m["kind"] != model.ChangeRollbackImage || m["target"] != "data/deployment/db" ||
		!strings.Contains(fmt.Sprint(m["err"]), "只能回滚第一个容器") {
		t.Errorf("日志带事件、标题、改动类型、对象与原因：%v", m)
	}
}
