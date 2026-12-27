package processor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/datahub/memory"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 上报方即使没有清理，清单副本注解也不得进入存储。
func TestProcessSnapshot_DropsManifestCopyAnnotations(t *testing.T) {
	const lastApplied = "kubectl.kubernetes.io/last-applied-configuration"
	store := memory.NewMemoryStore(time.Hour, time.Minute, time.Hour)
	proc := NewProcessor(Config{Store: store})

	snapshot := &cluster.ClusterSnapshot{
		ClusterID: "c1",
		Deployments: []cluster.Deployment{{
			Annotations: map[string]string{lastApplied: `{"kind":"Deployment"}`, "team": "platform"},
			Template:    cluster.PodTemplate{Annotations: map[string]string{lastApplied: "{}"}},
		}},
	}
	if err := proc.ProcessSnapshot(context.Background(), "c1", snapshot); err != nil {
		t.Fatalf("ProcessSnapshot: %v", err)
	}
	proc.WaitIdle()

	stored, err := store.GetSnapshot("c1")
	if err != nil || stored == nil {
		t.Fatalf("GetSnapshot: %v, %v", stored, err)
	}
	deployment := stored.Deployments[0]
	if _, ok := deployment.Annotations[lastApplied]; ok {
		t.Error("Deployment 的清单副本注解进入了存储")
	}
	if _, ok := deployment.Template.Annotations[lastApplied]; ok {
		t.Error("Pod 模板的清单副本注解进入了存储")
	}
	if deployment.Annotations["team"] != "platform" {
		t.Errorf("普通注解丢失: %v", deployment.Annotations)
	}
}

// 直接写在环境变量上的 AtlHyper 自己的凭据不进存储；别的字面值照留
func TestProcessSnapshot_HidesOwnCredentials(t *testing.T) {
	store := memory.NewMemoryStore(time.Hour, time.Minute, time.Hour)
	proc := NewProcessor(Config{Store: store})
	envs := func() []cluster.EnvVar {
		return []cluster.EnvVar{{Name: "MASTER_JWT_SECRET", Value: "placeholder-value"}, {Name: "MASTER_TIMEZONE", Value: "UTC"}}
	}
	template := func() cluster.PodTemplate {
		return cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Envs: envs()}}, Sidecars: []cluster.ContainerDetail{{Envs: envs()}}}
	}
	if err := proc.ProcessSnapshot(context.Background(), "c1", &cluster.ClusterSnapshot{ClusterID: "c1",
		Pods:        []cluster.Pod{{Containers: []cluster.PodContainerDetail{{Envs: envs()}}, InitContainers: []cluster.PodContainerDetail{{Envs: envs()}}}},
		Deployments: []cluster.Deployment{{Template: template()}}, StatefulSets: []cluster.StatefulSet{{Template: template()}},
		DaemonSets: []cluster.DaemonSet{{Template: template()}}, Jobs: []cluster.Job{{Template: template()}}, CronJobs: []cluster.CronJob{{Template: template()}},
	}); err != nil {
		t.Fatal(err)
	}
	proc.WaitIdle()
	stored, err := store.GetSnapshot("c1")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(stored)
	if out := string(b); strings.Contains(out, "placeholder-value") || strings.Count(out, `"withheld":true`) != 12 || strings.Count(out, `"UTC"`) != 12 {
		t.Errorf("存下的快照：%s", out)
	}
}

func TestStaleKindsKey(t *testing.T) {
	got := staleKindsKey([]cluster.StaleKind{{Kind: "deployments"}, {Kind: "ingresses", Unavailable: true}})
	if got != "deployments（沿用） / ingresses（留空）" {
		t.Errorf("staleKindsKey = %q", got)
	}
	if staleKindsKey(nil) != "" {
		t.Error("没有没采到的类别时应为空")
	}
}

// enrichRecorder 记下补快照时看到的东西，并在快照上留一个记号
type enrichRecorder struct {
	clusterID string
	stored    bool // 补的时候快照是否已经在存储里
	store     *memory.MemoryStore
}

func (r *enrichRecorder) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	r.clusterID = clusterID
	got, _ := r.store.GetSnapshot(clusterID)
	r.stored = got != nil
	snap.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}}
}

// 补对应在写入存储之前：存进去、读出来的快照就带着补上的
func TestProcessSnapshot_EnrichesBeforeStoring(t *testing.T) {
	store := memory.NewMemoryStore(time.Hour, time.Minute, time.Hour)
	rec := &enrichRecorder{store: store}
	proc := NewProcessor(Config{Store: store, Enricher: rec})
	if err := proc.ProcessSnapshot(context.Background(), "c1", &cluster.ClusterSnapshot{ClusterID: "c1"}); err != nil {
		t.Fatal(err)
	}
	proc.WaitIdle()
	if rec.clusterID != "c1" || rec.stored {
		t.Errorf("应在写入存储之前、按集群调用：%+v", rec)
	}
	stored, _ := store.GetSnapshot("c1")
	if stored == nil || stored.OTel == nil || len(stored.OTel.ServiceWorkloads) != 1 {
		t.Errorf("存储里的快照应带着补上的：%+v", stored)
	}
}
