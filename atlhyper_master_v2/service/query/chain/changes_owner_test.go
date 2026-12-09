package chain

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func ownerChainSnapshot() *cluster.ClusterSnapshot {
	pod := func(name, kind, owner string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: kind, OwnerName: owner}}
	}
	return &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{
			pod("cache-0", "StatefulSet", "cache"),
			pod("backup-123-p", "Job", "backup-123"),
			pod("store-0", "StoreCluster", "store-0"),
			pod("store-1", "StoreCluster", "store-1"),
		},
		Jobs: []cluster.Job{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "backup-123", OwnerKind: "CronJob", OwnerName: "backup"}}},
	}
}

func ownerPodLane(name string) model.ChainLane {
	return model.ChainLane{Entity: model.ChainEntity{Key: "shop/pod/" + name, Kind: "pod", Namespace: "shop", Name: name}}
}

// Pod 一环按属主链认有关的对象：StatefulSet、Job 与它的 CronJob 都算
func TestRelatedKeys_PodOwnerChain(t *testing.T) {
	c := &model.IncidentChain{Lanes: []model.ChainLane{ownerPodLane("cache-0"), ownerPodLane("backup-123-p")}}
	related := RelatedKeys(c, "", ownerChainSnapshot())
	for _, k := range []string{"shop/pod/cache-0", "shop/statefulset/cache", "shop/pod/backup-123-p", "shop/job/backup-123", "shop/cronjob/backup"} {
		if !related[k] {
			t.Errorf("缺 %s：%v", k, related)
		}
	}
}

// Pod 的属主是 AtlHyper 不记录变更的对象（自定义资源）：结论里写明，免得「有关的变更为空」被读成「没有变更」；同一个属主只写一次
func TestWithUnrecordedOwners(t *testing.T) {
	c := &model.IncidentChain{
		Lanes:         []model.ChainLane{ownerPodLane("store-0"), ownerPodLane("store-1"), ownerPodLane("cache-0")},
		ChangeSummary: []model.Phrase{model.NewPhrase(insight.CodeChangesNoneInWindow, nil)},
	}
	WithUnrecordedOwners(c, ownerChainSnapshot())
	var got []model.Phrase
	for _, p := range c.ChangeSummary {
		if p.Code == insight.CodeChangesOwnerUnrecorded {
			got = append(got, p)
		}
	}
	if len(got) != 2 {
		t.Fatalf("两个不同的自定义资源属主各一句：%+v", c.ChangeSummary)
	}
	p := got[0]
	if p.Params["kind"] != "StoreCluster" || p.Params["namespace"] != "shop" || p.Params["name"] != "store-0" || p.Params["pod"] != "store-0" {
		t.Errorf("参数：%+v", p.Params)
	}

	// 属主都记变更的：不加
	plain := &model.IncidentChain{Lanes: []model.ChainLane{ownerPodLane("cache-0")}}
	WithUnrecordedOwners(plain, ownerChainSnapshot())
	if len(plain.ChangeSummary) != 0 {
		t.Errorf("属主记变更时不加：%+v", plain.ChangeSummary)
	}
	// 没有快照：不加
	WithUnrecordedOwners(plain, nil)
	if len(plain.ChangeSummary) != 0 {
		t.Errorf("没有快照时不加：%+v", plain.ChangeSummary)
	}
}

// Pod 所在节点的变更（重启、封锁）对这起事件算「有关」：不进「无关」的折叠
func TestRelatedKeys_PodNode(t *testing.T) {
	snap := ownerChainSnapshot()
	for i := range snap.Pods {
		if snap.Pods[i].Summary.Name == "cache-0" {
			snap.Pods[i].Summary.NodeName = "n1"
		}
	}
	c := &model.IncidentChain{Lanes: []model.ChainLane{ownerPodLane("cache-0")}}
	if related := RelatedKeys(c, "", snap); !related["_cluster/node/n1"] {
		t.Errorf("Pod 所在的节点有关：%v", related)
	}
}
