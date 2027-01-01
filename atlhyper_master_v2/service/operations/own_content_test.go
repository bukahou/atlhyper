package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
)

const heldValue = "placeholder-value"

type snapshotStub struct {
	snap *cluster.ClusterSnapshot
	err  error
}

func (snapshotStub) IsClusterOnline(string) bool { return true }

func (s snapshotStub) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, s.err }

func metaOf(namespace, name string) kube.CommonMeta {
	return kube.CommonMeta{Namespace: namespace, Name: name}
}

// ownContentSnapshot 主控在 ops 命名空间里用着 signing；旁边有别的应用的
func ownContentSnapshot() *cluster.ClusterSnapshot {
	pod := func(ns, variable, ref string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: "p"}, Containers: []cluster.PodContainerDetail{{Envs: []cluster.EnvVar{{Name: variable, ValueFrom: "secret:" + ref}}}}}
	}
	return &cluster.ClusterSnapshot{AgentNamespace: "station",
		Pods: []cluster.Pod{pod("ops", "MASTER_JWT_SECRET", "signing"), pod("ops", "DB_PASSWORD", "db"), pod("station", "AGENT_MASTER_TOKEN", "token"), pod("ops", "MASTER_ENCRYPTION_KEY", "fresh")},
		Secrets: []cluster.Secret{
			{CommonMeta: metaOf("ops", "signing"), DataKeys: []string{"a"}},
			{CommonMeta: metaOf("ops", "db"), DataKeys: []string{"password"}},
			{CommonMeta: metaOf("backup", "copied"), DataKeys: []string{"MASTER_ENCRYPTION_KEY"}},
		},
		ConfigMaps: []cluster.ConfigMap{
			{CommonMeta: metaOf("ops", "settings"), DataKeys: []string{"MASTER_TIMEZONE", "AGENT_CLICKHOUSE_ENDPOINT"}},
			{CommonMeta: metaOf("ops", "careless"), DataKeys: []string{"MASTER_ADMIN_PASSWORD"}},
			{CommonMeta: metaOf("ops", "blank"), DataKeys: []string{"MASTER_ENCRYPTION_PREVIOUS_KEYS"}, KeySizes: map[string]int64{"MASTER_ENCRYPTION_PREVIOUS_KEYS": 0}},
		}}
}

func contentRequest(action, namespace, name string) *model.CreateCommandRequest {
	return &model.CreateCommandRequest{ClusterID: "c1", Action: action, Source: command.SourceWeb, TargetNamespace: namespace, TargetName: name}
}

// AtlHyper 自己的凭据：快照里认得出的不下发；快照里还认不出的，读出来之后再判，不交出去
func TestExecuteCommandSync_OwnContentIsWithheld(t *testing.T) {
	const secret, configMap = command.ActionGetSecret, command.ActionGetConfigMap
	for _, c := range []struct {
		action, namespace, name string
		answer                  map[string]string // Station 的回答
		sent, given             bool
	}{
		{secret, "ops", "signing", nil, false, false},
		{secret, "backup", "copied", nil, false, false},
		{secret, "ops", "db", map[string]string{"password": heldValue}, true, true},
		{secret, "ops", "fresh", map[string]string{"k": heldValue}, true, false},                                                                // 快照里还没有这个 Secret，但主控的 Pod 引用着它
		{secret, "shop", "new-copy", map[string]string{"MASTER_JWT_SECRET": heldValue}, true, false},                                            // 快照里还没有，看键名
		{configMap, "ops", "careless", nil, false, false},                                                                                       //
		{configMap, "ops", "settings", map[string]string{"MASTER_TIMEZONE": heldValue}, true, true},                                             //
		{configMap, "ops", "blank", map[string]string{"MASTER_ENCRYPTION_PREVIOUS_KEYS": ""}, true, true},                                       // 键在、值是空的
		{configMap, "ops", "settings", map[string]string{"AGENT_CLICKHOUSE_ENDPOINT": "clickhouse://u:" + heldValue + "@db:9000"}, true, false}, // 地址里写着密码
	} {
		output, _ := json.Marshal(c.answer)
		bus := &mockProducer{waitResult: &command.Result{Success: true, Output: string(output)}}
		svc := NewCommandService(bus, &mockCommandRepo{}, snapshotStub{snap: ownContentSnapshot()})
		res, err := svc.ExecuteCommandSync(context.Background(), contentRequest(c.action, c.namespace, c.name), time.Second)
		label := c.action + " " + c.namespace + "/" + c.name
		if sent := bus.enqueuedCmd != nil; sent != c.sent {
			t.Errorf("%s：下发了 = %v", label, sent)
		}
		switch {
		case !c.sent:
			if !errors.Is(err, model.ErrOwnCredentials) {
				t.Errorf("%s：err = %v", label, err)
			}
		case err != nil:
			t.Errorf("%s：%v", label, err)
		case c.given:
			if !res.Success || res.Output != string(output) {
				t.Errorf("%s：应照常给出：%+v", label, res)
			}
		default:
			if res.Success || res.Code != command.CodeWithheld || strings.Contains(res.Output+res.Error, heldValue) {
				t.Errorf("%s：不该给出内容：%+v", label, res)
			}
		}
	}
}

// 判断不了就不下发：还没收到这个集群的快照（主控刚起来）、读快照出错
func TestExecuteCommandSync_ContentNotSentWithoutSnapshot(t *testing.T) {
	for name, presence := range map[string]ClusterPresence{"还没收到快照": snapshotStub{}, "读快照出错": snapshotStub{err: errors.New("x")}} {
		bus := &mockProducer{waitResult: &command.Result{Success: true, Output: `{"password":"placeholder-value"}`}}
		svc := NewCommandService(bus, &mockCommandRepo{}, presence)
		if _, err := svc.ExecuteCommandSync(context.Background(), contentRequest(command.ActionGetSecret, "ops", "db"), time.Second); !errors.Is(err, model.ErrOwnershipUnknown) || bus.enqueuedCmd != nil {
			t.Errorf("%s：err = %v，下发了 = %v", name, err, bus.enqueuedCmd != nil)
		}
	}
}
