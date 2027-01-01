package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/store/database"
)

// 查不到时把名字认出来：链路里的服务名写成 Deployment、Pod 都说清对到谁；一个都认不到时给名字最像的
func TestQueryCluster_NotFoundNamesTheWorkload(t *testing.T) {
	tool := queryClusterTool(Deps{Commands: notFoundCommands{}, Snapshots: fakeSnaps{namedSnapshot()}})
	ctx := toolkit.WithInvocation(context.Background(), testInvocation())
	for params, wants := range map[string][]string{
		`{"action":"get","kind":"Deployment","namespace":"shop","name":"checkout-svc"}`:           {"链路里的服务名", "Deployment shop/checkout"},
		`{"action":"get","kind":"Pod","namespace":"shop","name":"checkout"}`:                      {"Deployment shop/checkout"},
		`{"action":"get","kind":"Deployment","namespace":"shop","name":"payment-gatewy"}`:         {"名字最像的", "Deployment shop/payment-gateway"},
		`{"action":"get_logs","kind":"Pod","namespace":"shop","name":"orders","tail_lines":10}`:   {"K8s Service", "Deployment shop/orders-api"},
		`{"action":"get","kind":"ServiceAccount","namespace":"shop","name":"checkout-svc-token"}`: nil, // 不是工作负载类的照旧
	} {
		_, err := tool.Call(ctx, "c1", allowAll, []byte(params))
		if !errors.Is(err, toolkit.ErrNotFound) && len(wants) > 0 {
			t.Errorf("%s：应为查不到：%v", params, err)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s：缺 %q：%v", params, want, err)
			}
		}
		if len(wants) == 0 && err != nil && strings.Contains(err.Error(), "最像") {
			t.Errorf("%s：不该给工作负载的提示：%v", params, err)
		}
	}
}

// 按名字查持久化事件一条也没有、而集群里没有叫这个的：写明名字认到了谁或最像的几个（没认到对象不等于没有事件）；真有这个对象时不加
func TestEventHistory_NoteWhenNameUnknown(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(eventHistoryTool(&fakeEventLog{byCluster: []*database.ClusterEvent{}}, fakeSnaps{namedSnapshot()}))
	onChatAndMCP(t, reg, "get_event_history", `{"namespace":"shop","involved_kind":"Deployment","involved_name":"checkout-svc"}`, func(t *testing.T, got map[string]any) {
		note, _ := got["note"].(string)
		if got["count"] != float64(0) || !strings.Contains(note, "链路里的服务名") || !strings.Contains(note, "Deployment shop/checkout") {
			t.Errorf("服务名：%v", got)
		}
	})
	onChatAndMCP(t, reg, "get_event_history", `{"namespace":"shop","involved_name":"payment-gatewy"}`, func(t *testing.T, got map[string]any) {
		note, _ := got["note"].(string)
		if !strings.Contains(note, "没有 Pod shop/payment-gatewy") || !strings.Contains(note, "Deployment shop/payment-gateway") {
			t.Errorf("写错的名字：%v", got)
		}
	})
	onChatAndMCP(t, reg, "get_event_history", `{"namespace":"shop","involved_kind":"Deployment","involved_name":"checkout"}`, func(t *testing.T, got map[string]any) {
		if note, ok := got["note"]; ok {
			t.Errorf("真有这个对象、没有事件时不加说明：%v", note)
		}
	})
}

// 对话与 MCP 两条通道按服务名查变更认到同一个工作负载
func TestListChanges_ServiceNameOnBothChannels(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(changesTool(&keyedChangesReader{}, nil, fakeSnaps{namedSnapshot()}))
	b, err := toolbase.NewToolBase(reg, &auditRows{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, caller := range everyChannel() {
		res, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "list_changes", Params: `{"entity":"shop/service/checkout-svc"}`})
		if err != nil || !strings.Contains(res.ForModel, "Deployment shop/checkout 最近 180 分钟没有变更") {
			t.Errorf("%s：%v %+v", caller.Channel, err, res)
		}
	}
}
