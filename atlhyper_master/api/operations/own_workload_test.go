package operations

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
)

// ownWorkloadSnapshot 主控、Station、每台节点上的 Agent 都在 ops 命名空间里，旁边有别的应用；ops-two 里是另一套，变量整份引入
func ownWorkloadSnapshot() *cluster.ClusterSnapshot {
	template := func(containers ...cluster.ContainerDetail) cluster.PodTemplate {
		return cluster.PodTemplate{Containers: containers}
	}
	reads := func(name string) cluster.ContainerDetail {
		return cluster.ContainerDetail{Name: "main", Envs: []cluster.EnvVar{{Name: name, ValueFrom: "secret:one"}}}
	}
	deployment := func(ns, name string, t cluster.PodTemplate) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: ns, Name: name}, Template: t}
	}
	return &cluster.ClusterSnapshot{AgentNamespace: "ops",
		Deployments: []cluster.Deployment{
			deployment("ops", "controller", template(reads("MASTER_JWT_SECRET"))),
			deployment("ops", "grafana", template(reads("GF_PASSWORD"))),
			deployment("ops-two", "controller", template(cluster.ContainerDetail{Name: "main", EnvFrom: []cluster.EnvFromSource{{Kind: cluster.EnvFromSecret, Name: "whole"}}})),
			deployment("shop", "checkout", template(reads("DB_PASSWORD"))),
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "ops", Name: "station"}, Template: template(cluster.ContainerDetail{Name: "store"}, reads("AGENT_MASTER_TOKEN"))}},
		DaemonSets:   []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "ops", Name: "agent"}, Template: template(cluster.ContainerDetail{Name: "collector"})}},
		Pods: []cluster.Pod{
			// 每台节点上的 Agent：自己的变量只在跑完就退的初始化容器上，模板里看不到
			{Summary: cluster.PodSummary{Namespace: "ops", Name: "agent-1", OwnerKind: "DaemonSet", OwnerName: "agent"}, Containers: []cluster.PodContainerDetail{{Name: "collector"}},
				InitContainers: []cluster.PodContainerDetail{{Name: "render", Envs: []cluster.EnvVar{{Name: "AGENT_STATION_URL"}}}}},
			{Summary: cluster.PodSummary{Namespace: "ops", Name: "station-0", OwnerKind: "StatefulSet", OwnerName: "station"}, Containers: []cluster.PodContainerDetail{{Envs: []cluster.EnvVar{{Name: "AGENT_MASTER_TOKEN"}}}}},
		},
		Secrets: []cluster.Secret{{CommonMeta: kube.CommonMeta{Namespace: "ops-two", Name: "whole"}, DataKeys: []string{"MASTER_ENCRYPTION_KEY"}}},
	}
}

func workloadRequest(action, kind, namespace, name string) *model.CreateCommandRequest {
	return &model.CreateCommandRequest{ClusterID: "c1", Action: action, Source: command.SourceWeb, TargetKind: kind, TargetNamespace: namespace, TargetName: name}
}

// AtlHyper 自己的工作负载（三层、另一套的）不下发换镜像与改副本数；重启、改资源、别的应用照下发
func TestCreateCommand_OwnWorkloadKeepsItsProgram(t *testing.T) {
	const image, scale = command.ActionUpdateImage, command.ActionScale
	for _, c := range []struct {
		action, kind, namespace, name string
		sent                          bool
	}{
		{image, "Deployment", "ops", "controller", false},
		{scale, "Deployment", "ops", "controller", false},
		{image, "StatefulSet", "ops", "station", false},
		{scale, "StatefulSet", "ops", "station", false},
		{image, "DaemonSet", "ops", "agent", false},
		{image, "Deployment", "ops-two", "controller", false},
		{command.ActionRestart, "Deployment", "ops", "controller", true},
		{command.ActionSetResources, "Deployment", "ops", "controller", true},
		{image, "Deployment", "ops", "grafana", true},
		{scale, "Deployment", "shop", "checkout", true},
		{image, "Deployment", "shop", "just-created", true}, // 快照里还没有：由 Station 判
	} {
		bus := &mockProducer{}
		svc := NewCommandService(bus, &mockCommandRepo{}, snapshotStub{snap: ownWorkloadSnapshot()})
		_, err := svc.CreateCommand(context.Background(), workloadRequest(c.action, c.kind, c.namespace, c.name))
		label := c.action + " " + c.kind + " " + c.namespace + "/" + c.name
		if sent := bus.enqueuedCmd != nil; sent != c.sent || (err == nil) != c.sent || !c.sent && !errors.Is(err, model.ErrOwnWorkload) {
			t.Errorf("%s：下发了 = %v，err = %v", label, sent, err)
		}
	}
}

// 还没收到快照（主控刚起来）、读快照出错：判断不了，不下发；重启不用判断，照下发
func TestCreateCommand_OwnWorkloadUnknownWithoutSnapshot(t *testing.T) {
	for name, presence := range map[string]ClusterPresence{"还没收到快照": snapshotStub{}, "读快照出错": snapshotStub{err: errors.New("x")}} {
		for action, sent := range map[string]bool{command.ActionScale: false, command.ActionUpdateImage: false, command.ActionRestart: true} {
			bus := &mockProducer{}
			_, err := NewCommandService(bus, &mockCommandRepo{}, presence).CreateCommand(context.Background(), workloadRequest(action, "Deployment", "shop", "checkout"))
			if (bus.enqueuedCmd != nil) != sent || !sent && !errors.Is(err, model.ErrOwnershipUnknown) {
				t.Errorf("%s，%s：下发了 = %v，err = %v", name, action, bus.enqueuedCmd != nil, err)
			}
		}
	}
}
