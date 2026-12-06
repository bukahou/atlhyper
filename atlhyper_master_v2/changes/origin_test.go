package changes

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

type fakeCommands struct {
	rows []*database.CommandHistory
	got  database.CommandQueryOpts
}

func (f *fakeCommands) List(_ context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	f.got = opts
	return f.rows, nil
}

// feedEvents 依次喂快照（第 i 份的时刻 t0 + 10i 秒），返回最后一份比出来的变更记录
func feedEvents(t *testing.T, cmds CommandFinder, snaps ...*cluster.ClusterSnapshot) []database.ChangeEvent {
	t.Helper()
	src := &fakeSource{}
	repo := &fakeRepo{}
	r := NewChangeRecorder(src, repo)
	if cmds != nil {
		r.WithCommands(cmds)
	}
	n := 0
	r.newID = func() string { n++; return fmt.Sprintf("id-%d", n) }
	before := 0
	for i, s := range snaps {
		s.FetchedAt = t0.Add(time.Duration(i) * 10 * time.Second)
		src.snap = s
		before = len(repo.events)
		r.OnSnapshot("c1")
	}
	return repo.events[before:]
}

func managed(name string, d time.Duration) cluster.FieldManager {
	return cluster.FieldManager{Manager: name, Operation: "Update", Time: at(d)}
}

func one(t *testing.T, events []database.ChangeEvent) database.ChangeEvent {
	t.Helper()
	if len(events) != 1 {
		t.Fatalf("要 1 条变更，得到 %d 条：%+v", len(events), events)
	}
	return events[0]
}

// Argo 同步：对象按实例标签归一个应用，这个应用在两份快照之间同步过 → argocd，带应用名、提交号前 7 位、是不是自动同步；
// 手动同步时 Argo 记下的发起人记进操作人
func TestOrigin_ArgoSync(t *testing.T) {
	app := cluster.ArgoApp{Namespace: "argocd", Name: "shop-dev", Syncs: []cluster.ArgoSync{
		{StartedAt: t0.Add(-time.Hour), FinishedAt: at(-time.Hour + time.Second), Revision: "0000000000000000000000000000000000000001", Automated: true},
		{StartedAt: t0.Add(3 * time.Second), FinishedAt: at(4 * time.Second), Revision: "abcdef0123456789abcdef0123456789abcdef01", InitiatedBy: "someone"},
	}}
	before := deployment("checkout", "checkout:v1", 1)
	after := deployment("checkout", "checkout:v1", 1)
	after.Template.Containers[0].Requests = map[string]string{"memory": "64Mi"}
	for _, d := range []*cluster.Deployment{&before, &after} {
		d.Labels = map[string]string{cluster.ArgoInstanceLabel: "shop-dev"}
	}
	e := one(t, feedEvents(t, nil,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}, ArgoApps: []cluster.ArgoApp{app}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}, ArgoApps: []cluster.ArgoApp{app}},
	))
	if e.Origin != OriginArgoCD || e.Actor != "someone" ||
		e.Detail != `{"argoApp":"shop-dev","argoAutomated":false,"argoRevision":"abcdef0","resourcesChanged":true}` {
		t.Errorf("%+v", e)
	}
}

// 归 Argo 管的应用这段时间没有同步、字段管理者也不是 Argo：不算 Argo
func TestOrigin_ArgoOwnedButNoSync(t *testing.T) {
	app := cluster.ArgoApp{Namespace: "argocd", Name: "shop-dev", Syncs: []cluster.ArgoSync{{StartedAt: t0.Add(-time.Hour), FinishedAt: at(-time.Hour)}}}
	before := deployment("checkout", "checkout:v1", 1)
	after := deployment("checkout", "checkout:v1", 2)
	for _, d := range []*cluster.Deployment{&before, &after} {
		d.Labels = map[string]string{cluster.ArgoInstanceLabel: "shop-dev"}
	}
	after.FieldManagers = []cluster.FieldManager{managed("kubectl-scale", 5*time.Second), managed("argocd-controller", -time.Hour)}
	e := one(t, feedEvents(t, nil,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}, ArgoApps: []cluster.ArgoApp{app}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}, ArgoApps: []cluster.ArgoApp{app}},
	))
	if e.Origin != OriginManual || e.Detail != `{"client":"kubectl-scale","replicas":{"from":1,"to":2},"scaledBy":"unknown"}` {
		t.Errorf("%+v", e)
	}
}

// AtlHyper 下发的指令：对象、动作、时间对得上 → atlhyper，记下指令编号（时间线上那条指令不再另列）
func TestOrigin_AtlHyperCommand(t *testing.T) {
	cmds := &fakeCommands{rows: []*database.CommandHistory{
		{CommandID: "cmd-1", Action: command.ActionScale, Status: command.StatusSuccess, CreatedAt: t0.Add(2 * time.Second)},
	}}
	e := one(t, feedEvents(t, cmds,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 1)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 2)}},
	))
	if e.Origin != OriginAtlHyper || e.CommandID != "cmd-1" ||
		e.Detail != `{"action":"scale","commandId":"cmd-1","replicas":{"from":1,"to":2},"scaledBy":"unknown"}` {
		t.Errorf("%+v", e)
	}
	g := cmds.got
	if g.TargetKind != "deployment" || g.TargetNamespace != "shop" || g.TargetName != "checkout" || len(g.Actions) != 1 || g.Actions[0] != command.ActionScale ||
		!g.Since.Equal(t0.Add(-commandLead)) || !g.Until.Equal(t0.Add(10*time.Second+fieldTimeSlack)) {
		t.Errorf("查指令的条件 %+v", g)
	}
	// 失败的指令不算
	cmds.rows[0].Status = command.StatusFailed
	e = one(t, feedEvents(t, cmds,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 1)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 2)}},
	))
	if e.Origin != OriginUnknown || e.CommandID != "" {
		t.Errorf("失败的指令：%+v", e)
	}
}

// 只改了重启注解 = 滚动重启（kubectl rollout restart 时带上客户端）；重启的同时改了别的 = 不是只重启
func TestOrigin_RestartOnly(t *testing.T) {
	before := deployment("checkout", "v1", 1)
	after := deployment("checkout", "v1", 1)
	after.Template.Annotations = map[string]string{restartedAtAnnotation: "2026-11-30T05:00:05Z"}
	after.FieldManagers = []cluster.FieldManager{managed("kubectl-rollout", 5*time.Second)}
	e := one(t, feedEvents(t, nil,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}},
	))
	if e.Origin != OriginRestart || e.Detail != `{"client":"kubectl-rollout","restarted":true}` {
		t.Errorf("%+v", e)
	}
	after.FieldManagers = nil
	after.Template.Containers[0].ReadinessProbe = &cluster.Probe{Type: "httpGet", Path: "/ready"}
	e = one(t, feedEvents(t, nil,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}},
	))
	if e.Origin != OriginUnknown || e.Detail != `{"parts":["probes"],"restarted":true}` {
		t.Errorf("重启加改探针：%+v", e)
	}
}

// 真改了 Pod 模板：写出改了哪一类（探针、挂载、命令、端口、调度、Pod 模板的注解……），认不出谁改的时给出改过它的别的客户端
func TestOrigin_PartsAndOtherClients(t *testing.T) {
	before := deployment("checkout", "v1", 1)
	after := deployment("checkout", "v1", 1)
	after.Template.Volumes = []cluster.VolumeSpec{{Name: "data", Type: "emptyDir"}}
	after.Template.Containers[0].VolumeMounts = []cluster.VolumeMount{{Name: "data", MountPath: "/data"}}
	after.Template.Containers[0].Args = []string{"--debug"}
	after.Template.NodeSelector = map[string]string{"disk": "ssd"}
	after.Template.Annotations = map[string]string{"team": "a"}
	after.FieldManagers = []cluster.FieldManager{managed("helm", 4*time.Second), managed("kube-controller-manager", 5*time.Second)}
	e := one(t, feedEvents(t, nil,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}},
	))
	if e.Origin != OriginUnknown || e.Detail != `{"clients":["helm"],"parts":["command","podMetadata","scheduling","volumes"]}` {
		t.Errorf("%+v", e)
	}
}

// HPA 调的副本数 → hpa；定时任务起的 Job 与它跑完 → schedule；字段管理者是 AtlHyper 但指令历史里对不上 → 仍是 atlhyper
func TestOrigin_HPAScheduleAndAgentManager(t *testing.T) {
	hpa := []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(15*time.Second))}
	e := one(t, feedEvents(t, nil,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 2)}, HPAs: hpa},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}, HPAs: hpa},
	))
	if e.Origin != OriginHPA {
		t.Errorf("HPA：%+v", e)
	}

	cron := cluster.Job{CommonMeta: meta("shop", "backup-1")}
	cron.OwnerKind, cron.OwnerName = "CronJob", "backup"
	events := feedEvents(t, nil, &cluster.ClusterSnapshot{Jobs: []cluster.Job{}}, &cluster.ClusterSnapshot{Jobs: []cluster.Job{cron}})
	if e := one(t, events); e.Kind != KindCronJobStarted || e.Origin != OriginSchedule {
		t.Errorf("定时任务：%+v", e)
	}

	after := deployment("checkout", "v2", 1)
	after.FieldManagers = []cluster.FieldManager{managed("atlhyper-agent", 5*time.Second)}
	e = one(t, feedEvents(t, &fakeCommands{},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 1)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}},
	))
	if e.Origin != OriginAtlHyper || e.CommandID != "" {
		t.Errorf("AtlHyper 的字段管理者：%+v", e)
	}
}

func TestShortRevisionAndLegacy(t *testing.T) {
	if shortRevision("abcdef0123456789abcdef0123456789abcdef01") != "abcdef0" || shortRevision("main") != "main" || shortRevision("1.2.3") != "1.2.3" {
		t.Error("shortRevision")
	}
	if LegacyOrigin(KindScale, map[string]any{"scaledBy": "hpa"}) != OriginHPA || LegacyOrigin(KindRollout, map[string]any{}) != OriginUnknown ||
		LegacyOrigin(KindCronJobStarted, nil) != OriginSchedule {
		t.Error("LegacyOrigin")
	}
}

// Master 重启后补记的发布（按 ReplicaSet 的创建时间）也判来源：那时归属的 Argo 应用在同步
func TestOrigin_BackfilledRolloutFromArgoSync(t *testing.T) {
	created := t0.Add(-10 * time.Minute)
	app := cluster.ArgoApp{Namespace: "argocd", Name: "shop-dev", Syncs: []cluster.ArgoSync{{StartedAt: created.Add(-2 * time.Second), FinishedAt: &created, Revision: "main", Automated: true}}}
	d := deployment("api", "api:v2", 1)
	d.Summary.CreatedAt = t0.Add(-24 * time.Hour)
	d.Labels = map[string]string{cluster.ArgoInstanceLabel: "shop-dev"}
	snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{d}, ArgoApps: []cluster.ArgoApp{app},
		ReplicaSets: []cluster.ReplicaSet{rs("1", "api:v1", d.Summary.CreatedAt), rs("2", "api:v2", created)}}
	src := &fakeSource{snap: snap}
	repo := &fakeRepo{}
	r := NewChangeRecorder(src, repo)
	r.now = func() time.Time { return t0 }
	r.OnSnapshot("c1")
	if len(repo.events) != 1 || repo.events[0].Origin != OriginArgoCD || repo.events[0].Detail != `{"argoApp":"shop-dev","argoAutomated":true,"argoRevision":"main","images":[{"container":"app","from":"api:v1","to":"api:v2"}]}` {
		t.Errorf("%+v", repo.events)
	}
}

// 作业的开始与结束不是「谁改了什么」：定时任务起的写定时任务；手动建的 Job 认得出客户端就写手动（客户端）；都认不出不写来源（none）
func TestOrigin_JobRuns(t *testing.T) {
	finishedJob := func(name, ownerKind, ownerName string, managers ...cluster.FieldManager) (cluster.Job, cluster.Job) {
		running := cluster.Job{CommonMeta: meta("shop", name), Active: 1, FieldManagers: managers}
		running.OwnerKind, running.OwnerName = ownerKind, ownerName
		done := running
		done.Active, done.Succeeded, done.Complete = 0, 1, true
		return running, done
	}
	creator := managed("kubectl-create", -time.Hour)

	running, done := finishedJob("backup-1", "CronJob", "backup")
	e := one(t, feedEvents(t, nil, &cluster.ClusterSnapshot{Jobs: []cluster.Job{running}}, &cluster.ClusterSnapshot{Jobs: []cluster.Job{done}}))
	if e.Kind != KindJobFinished || e.Origin != OriginSchedule {
		t.Errorf("定时任务起的 Job 跑完：%+v", e)
	}

	running, done = finishedJob("migrate", "", "", creator)
	e = one(t, feedEvents(t, nil, &cluster.ClusterSnapshot{Jobs: []cluster.Job{running}}, &cluster.ClusterSnapshot{Jobs: []cluster.Job{done}}))
	if e.Origin != OriginManual || e.Detail != `{"client":"kubectl-create","result":"succeeded"}` {
		t.Errorf("手动建的 Job 跑完：%+v", e)
	}

	fromCron, _ := finishedJob("backup-manual", "CronJob", "backup", creator)
	e = one(t, feedEvents(t, nil, &cluster.ClusterSnapshot{Jobs: []cluster.Job{}}, &cluster.ClusterSnapshot{Jobs: []cluster.Job{fromCron}}))
	if e.Kind != KindCronJobStarted || e.Origin != OriginManual || e.Detail != `{"client":"kubectl-create","job":"backup-manual"}` {
		t.Errorf("从定时任务手动起的 Job：%+v", e)
	}

	running, done = finishedJob("hook", "", "", managed("helm", -time.Hour))
	e = one(t, feedEvents(t, nil, &cluster.ClusterSnapshot{Jobs: []cluster.Job{running}}, &cluster.ClusterSnapshot{Jobs: []cluster.Job{done}}))
	if e.Origin != OriginNone || e.Detail != `{"result":"succeeded"}` {
		t.Errorf("认不出谁起的 Job：不写来源：%+v", e)
	}
	if LegacyOrigin(KindJobFinished, map[string]any{}) != OriginNone {
		t.Error("更早记下的 Job 跑完：不写来源")
	}
}
