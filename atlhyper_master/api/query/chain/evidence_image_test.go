package chain

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
)

// imageSnap 一个 StatefulSet（不在滚动更新中）与它的 Pod：app 容器的镜像是 podImage，另有模板里没有的旁路容器
func imageSnap(podImage string) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "inventory-db", Namespace: "data", Replicas: 1, Updated: 1},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "registry.example.com/data/db:1.4"}}}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Name: "inventory-db-0", Namespace: "data", OwnerKind: "StatefulSet", OwnerName: "inventory-db"},
			Containers: []cluster.PodContainerDetail{{Name: "app", Image: podImage}, {Name: "mesh-proxy", Image: "registry.example.com/mesh/proxy:2.0"}}}},
	}
}

// Pod 成员的镜像与模板不一致：证据里多一节（容器、现在的镜像、模板写的）
func TestEvidence_PodImageDrift(t *testing.T) {
	e := Evidence(laneOf("pod", "data", "inventory-db-0", model.ChainRoleRoot), imageSnap("registry.example.com/pause:3.10"), evidenceWindow)
	var sec *model.EvidenceSection
	for i := range e.Sections {
		if e.Sections[i].Title.Code == phrases.CodeEvidencePodImage {
			sec = &e.Sections[i]
		}
	}
	if sec == nil || len(sec.Items) != 1 || sec.Items[0].Tone != model.ToneWarn || sec.Items[0].Text.Code != phrases.CodeEvidencePodImageDrift {
		t.Fatalf("镜像那一节：%+v", e.Sections)
	}
	p := sec.Items[0].Text.Params
	if p["container"] != "app" || p["image"] != "registry.example.com/pause:3.10" || p["template"] != "registry.example.com/data/db:1.4" {
		t.Errorf("参数：%+v", p)
	}
	// 对照：与模板一致（旁路容器不比）时没有这一节
	for _, s := range Evidence(laneOf("pod", "data", "inventory-db-0", model.ChainRoleRoot), imageSnap("registry.example.com/data/db:1.4"), evidenceWindow).Sections {
		if s.Title.Code == phrases.CodeEvidencePodImage {
			t.Errorf("一致时不该有：%+v", s)
		}
	}
}

// 新版 Agent 另报 spec 写的镜像：与模板比的是它，不是运行中的（运行中的写法、标签可能与 spec 不同）；
// 旧版 Agent 不带 SpecImage 时照旧比 Image
func TestEvidence_PodImageDrift_UsesSpecImage(t *testing.T) {
	hasDrift := func(snap *cluster.ClusterSnapshot) bool {
		for _, s := range Evidence(laneOf("pod", "data", "inventory-db-0", model.ChainRoleRoot), snap, evidenceWindow).Sections {
			if s.Title.Code == phrases.CodeEvidencePodImage {
				return true
			}
		}
		return false
	}
	same := imageSnap("registry.example.com/data/db:1.4-running")
	same.Pods[0].Containers[0].SpecImage = "registry.example.com/data/db:1.4"
	if hasDrift(same) {
		t.Error("spec 写的与模板一致：不算就地改动")
	}
	patched := imageSnap("registry.example.com/data/db:1.4")
	patched.Pods[0].Containers[0].SpecImage = "registry.example.com/pause:3.10"
	if !hasDrift(patched) {
		t.Error("spec 被就地改了（容器还没换）：算就地改动")
	}
	if !hasDrift(imageSnap("registry.example.com/pause:3.10")) {
		t.Error("旧版 Agent（没有 SpecImage）照旧比运行中的")
	}
}
