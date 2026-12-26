package changes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

type fakeSource struct{ snap *cluster.ClusterSnapshot }

func (f *fakeSource) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

type fakeRepo struct {
	events []database.ChangeEvent
	fail   error
}

func (f *fakeRepo) InsertBatch(_ context.Context, events []database.ChangeEvent) error {
	if f.fail != nil {
		return f.fail
	}
	f.events = append(f.events, events...)
	return nil
}
func (f *fakeRepo) List(context.Context, database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	return nil, nil
}
func (f *fakeRepo) Count(context.Context, database.ChangeEventQuery) (int64, error) { return 0, nil }
func (f *fakeRepo) LatestByKind(context.Context, string, string) (map[string]time.Time, error) {
	return nil, nil
}
func (f *fakeRepo) SetReleaseCheck(context.Context, []string, string) error { return nil }
func (f *fakeRepo) DeleteBefore(context.Context, time.Time) (int64, error)  { return 0, nil }
func (f *fakeRepo) AbsorbedCommandIDs(context.Context, string, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

var t0 = time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)

func int32p(v int32) *int32 { return &v }

func deployment(name, image string, replicas int32) cluster.Deployment {
	return cluster.Deployment{
		Summary:  cluster.DeploymentSummary{Name: name, Namespace: "shop", Replicas: replicas},
		Spec:     cluster.DeploymentSpec{Replicas: int32p(replicas)},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: image, Requests: map[string]string{"memory": "256Mi"}}}},
	}
}

func meta(ns, name string) model_v3.CommonMeta { return model_v3.CommonMeta{Namespace: ns, Name: name} }

// 依次喂快照，返回每一份之后新增的变更（种类 实体 detail）
func feed(t *testing.T, snaps ...*cluster.ClusterSnapshot) [][]string {
	t.Helper()
	src := &fakeSource{}
	repo := &fakeRepo{}
	r := NewChangeRecorder(src, repo)
	n := 0
	r.newID = func() string { n++; return fmt.Sprintf("id-%d", n) }
	var rounds [][]string
	for i, s := range snaps {
		s.FetchedAt = t0.Add(time.Duration(i) * 10 * time.Second)
		src.snap = s
		before := len(repo.events)
		r.OnSnapshot("c1")
		round := []string{}
		for _, e := range repo.events[before:] {
			if !e.At.Equal(s.FetchedAt) || e.ClusterID != "c1" || e.Source != SourceK8s {
				t.Errorf("时间 / 集群 / 来源不对：%+v", e)
			}
			round = append(round, e.Kind+" "+e.EntityKey+" "+e.Detail)
		}
		rounds = append(rounds, round)
	}
	return rounds
}

func expectRound(t *testing.T, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("got  %s\nwant %s", a, b)
	}
}

func TestRecorder_FirstSnapshotIsBaseline(t *testing.T) {
	rounds := feed(t, &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v1", 3)}})
	expectRound(t, rounds[0])
}

func TestRecorder_RolloutAndScale(t *testing.T) {
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v1", 3)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v2", 3)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v2", 5)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v2", 5)}},
	)
	expectRound(t, rounds[1], `rollout shop/deployment/checkout {"images":[{"container":"app","from":"checkout:v1","to":"checkout:v2"}]}`)
	expectRound(t, rounds[2], `scale shop/deployment/checkout {"replicas":{"from":3,"to":5},"scaledBy":"unknown"}`) // 旧版 Agent 不带 hpas
	expectRound(t, rounds[3])
}

func TestRecorder_RolloutDetailResourcesAndEnv(t *testing.T) {
	before := deployment("checkout", "checkout:v1", 3)
	after := deployment("checkout", "checkout:v1", 3)
	after.Template.Containers[0].Requests = map[string]string{"memory": "512Mi"}
	after.Template.Containers[0].Envs = []cluster.EnvVar{{Name: "A", Value: "secret-ish"}}
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{after}},
	)
	// 环境变量只给个数，值不进记录
	expectRound(t, rounds[1], `rollout shop/deployment/checkout {"envCount":{"from":0,"to":1},"resourcesChanged":true}`)
}

func TestRecorder_CreatedAndDeletedAreNotChanges(t *testing.T) {
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("catalog", "v1", 1)}},
	)
	expectRound(t, rounds[1])
}

func TestRecorder_ConfigChanged(t *testing.T) {
	cm := func(rv string) cluster.ConfigMap {
		return cluster.ConfigMap{CommonMeta: meta("shop", "app"), ResourceVersion: rv}
	}
	sec := func(rv string) cluster.Secret {
		return cluster.Secret{CommonMeta: meta("shop", "db"), ResourceVersion: rv}
	}
	rounds := feed(t,
		&cluster.ClusterSnapshot{ConfigMaps: []cluster.ConfigMap{cm("1")}, Secrets: []cluster.Secret{sec("7")}},
		&cluster.ClusterSnapshot{ConfigMaps: []cluster.ConfigMap{cm("2")}, Secrets: []cluster.Secret{sec("8")}},
		// 旧版 Agent 不带版本号：不比
		&cluster.ClusterSnapshot{ConfigMaps: []cluster.ConfigMap{cm("")}, Secrets: []cluster.Secret{sec("8")}},
	)
	expectRound(t, rounds[1],
		`config_changed shop/configmap/app {"kind":"configmap"}`,
		`config_changed shop/secret/db {"kind":"secret"}`)
	expectRound(t, rounds[2])
}

// 本轮没采到的类别不比；下一轮采到时和最后一次真正采到的比
func TestRecorder_StaleKindsAreCarried(t *testing.T) {
	stale := []cluster.StaleKind{{Kind: "deployments"}}
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}},
		&cluster.ClusterSnapshot{StaleKinds: stale},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v2", 3)}},
	)
	expectRound(t, rounds[1])
	expectRound(t, rounds[2], `rollout shop/deployment/checkout {"images":[{"container":"app","from":"v1","to":"v2"}]}`)
}

func TestRecorder_Jobs(t *testing.T) {
	start := t0.Add(-time.Minute)
	finish := t0.Add(time.Minute)
	running := cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "report-1", OwnerKind: "CronJob", OwnerName: "report"}, Active: 1, StartTime: &start}
	done := running
	done.Active, done.Succeeded, done.Complete, done.FinishTime = 0, 1, true, &finish
	failedAtOnce := cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "migrate"}, Failed: 2, Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded"}}}
	rounds := feed(t,
		&cluster.ClusterSnapshot{},
		&cluster.ClusterSnapshot{Jobs: []cluster.Job{running}},
		&cluster.ClusterSnapshot{Jobs: []cluster.Job{done}},
		&cluster.ClusterSnapshot{Jobs: []cluster.Job{done, failedAtOnce}},
	)
	expectRound(t, rounds[1], `cronjob_started shop/cronjob/report {"job":"report-1"}`)
	expectRound(t, rounds[2], `job_finished shop/job/report-1 {"durationSeconds":120,"result":"succeeded"}`)
	expectRound(t, rounds[3], `job_finished shop/job/migrate {"result":"failed"}`)
}

// Master 重启后第一份快照里 Job 没采到：第一次采到 Job 的那份只当基线，已有的 Job 不补记成刚开始 / 刚结束
func TestRecorder_JobsUnseenAtBaseline(t *testing.T) {
	finish := t0.Add(-2 * time.Hour)
	old := cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "report-1", OwnerKind: "CronJob", OwnerName: "report"}, Succeeded: 1, Complete: true, FinishTime: &finish}
	fresh := cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "report-2", OwnerKind: "CronJob", OwnerName: "report"}, Active: 1}
	stale := []cluster.StaleKind{{Kind: "jobs"}}
	rounds := feed(t,
		&cluster.ClusterSnapshot{StaleKinds: stale},
		&cluster.ClusterSnapshot{StaleKinds: stale},
		&cluster.ClusterSnapshot{Jobs: []cluster.Job{old}},
		&cluster.ClusterSnapshot{Jobs: []cluster.Job{old, fresh}},
	)
	expectRound(t, rounds[1])
	expectRound(t, rounds[2])
	expectRound(t, rounds[3], `cronjob_started shop/cronjob/report {"job":"report-2"}`)
}

func TestRecorder_NodeCordon(t *testing.T) {
	node := func(unschedulable bool) cluster.Node {
		return cluster.Node{Summary: cluster.NodeSummary{Name: "node-a"}, Spec: cluster.NodeSpec{Unschedulable: unschedulable}}
	}
	rounds := feed(t,
		&cluster.ClusterSnapshot{Nodes: []cluster.Node{node(false)}},
		&cluster.ClusterSnapshot{Nodes: []cluster.Node{node(true)}},
		&cluster.ClusterSnapshot{Nodes: []cluster.Node{node(false)}},
	)
	expectRound(t, rounds[1], `node_cordoned _cluster/node/node-a {}`)
	expectRound(t, rounds[2], `node_uncordoned _cluster/node/node-a {}`)
}

// 写库失败只留日志：状态照样前进，下一份不会重复报同一个变更
func TestRecorder_WriteFailureDoesNotRepeat(t *testing.T) {
	src := &fakeSource{snap: &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}}}
	repo := &fakeRepo{}
	r := NewChangeRecorder(src, repo)
	r.OnSnapshot("c1")
	src.snap = &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v2", 3)}}
	repo.fail = errors.New("disk full")
	r.OnSnapshot("c1")
	repo.fail = nil
	r.OnSnapshot("c1")
	if len(repo.events) != 0 {
		t.Errorf("不该重复记录：%+v", repo.events)
	}
}

// Agent 升级后第一次报 envFrom：模板的样子（签名）跟着变了，但 K8s 里没有发布，不能记成发布；
// 之后两份都报了 envFrom，再改 envFrom 才算发布
func TestRecorder_EnvFromFirstReportedIsNotARollout(t *testing.T) {
	plain := deployment("checkout", "checkout:v1", 3)
	withFrom := func(names ...string) cluster.Deployment {
		d := deployment("checkout", "checkout:v1", 3)
		for _, n := range names {
			d.Template.Containers[0].EnvFrom = append(d.Template.Containers[0].EnvFrom, cluster.EnvFromSource{Kind: cluster.EnvFromConfigMap, Name: n})
		}
		return d
	}
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{plain}},                              // 旧 Agent：不报 envFrom
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{withFrom("checkout-env")}},           // 新 Agent 第一次报
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{withFrom("checkout-env")}},           // 没变
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{withFrom("checkout-env", "shared")}}, // 真改了 envFrom
	)
	expectRound(t, rounds[1])
	expectRound(t, rounds[2])
	if len(rounds[3]) != 1 || rounds[3][0][:len("rollout shop/deployment/checkout")] != "rollout shop/deployment/checkout" {
		t.Errorf("改了 envFrom 要记一次发布：%v", rounds[3])
	}
}

// 镜像、资源、环境变量个数都没变的发布也说清改了什么：滚动重启（restartedAt 注解变了）、环境变量的值改了（个数没变；值不进记录）
func TestRecorder_RolloutDetailRestartAndEnvValues(t *testing.T) {
	before := deployment("checkout", "checkout:v1", 3)
	before.Template.Annotations = map[string]string{"kubectl.kubernetes.io/restartedAt": "2026-12-04T00:00:00Z"}
	before.Template.Containers[0].Envs = []cluster.EnvVar{{Name: "A", Value: "1"}}
	restarted := deployment("checkout", "checkout:v1", 3)
	restarted.Template.Annotations = map[string]string{"kubectl.kubernetes.io/restartedAt": "2026-12-04T00:53:00Z"}
	restarted.Template.Containers[0].Envs = []cluster.EnvVar{{Name: "A", Value: "1"}}
	envValue := deployment("checkout", "checkout:v1", 3)
	envValue.Template.Annotations = restarted.Template.Annotations
	envValue.Template.Containers[0].Envs = []cluster.EnvVar{{Name: "A", Value: "2"}}
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{before}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{restarted}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{envValue}},
	)
	expectRound(t, rounds[1], `rollout shop/deployment/checkout {"restarted":true}`)
	expectRound(t, rounds[2], `rollout shop/deployment/checkout {"envChanged":true}`)
}
