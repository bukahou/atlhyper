package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 页面用的那一份服务就能接上
var _ EnvironmentReader = (*envcheck.Service)(nil)

type fakeEnvironmentReader struct {
	check model.EnvironmentCheck
	err   error
}

func (f fakeEnvironmentReader) CheckAs(context.Context, string, func(*cluster.ClusterSnapshot) *cluster.ClusterSnapshot) (*model.EnvironmentCheck, error) {
	return &f.check, f.err
}

// query_environment：与页面同一份判断，命令照抄；说不出来的单独一类；没接上、没有这个集群时是错误，不是空结果
func TestQueryEnvironment(t *testing.T) {
	at, missing := "2026-01-01T00:00:00Z", model.NewPhrase(model.EnvIngressMissing, nil)
	command := "helm upgrade ingress-nginx ingress-nginx --repo https://kubernetes.github.io/ingress-nginx -n ingress-nginx --version 4.11.3 --reuse-values --set controller.metrics.enabled=true"
	tool := environmentTool(Deps{Environment: fakeEnvironmentReader{check: model.EnvironmentCheck{ClusterID: "c1", CheckedAt: &at,
		Summary: model.NewPhrase(model.EnvSummaryTodo, map[string]any{"todo": 1}),
		Tags:    []model.Phrase{model.NewPhrase(model.EnvTagIngress, map[string]any{"kinds": []string{"ingress-nginx"}})},
		Todo: []model.EnvironmentItem{{Key: model.EnvironmentIngress, Tone: model.ToneWarn, Tag: model.NewPhrase(model.EnvStateOff, nil),
			Why: model.NewPhrase(model.EnvIngressNoMetrics, map[string]any{"kinds": []string{"ingress-nginx"}}), Missing: &missing,
			How: &model.EnvironmentHow{Kind: model.EnvironmentHowCommand, Code: command, Link: model.EnvironmentLinkIngress, Hosts: []string{}}}},
		Unknown: []model.EnvironmentRow{{Key: model.EnvironmentDrops, Text: model.NewPhrase(model.EnvDropsUnread, nil)}},
	}}})
	raw, err := tool.Call(t.Context(), "c1", allowAll, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var got environmentForModel
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.CheckedAt == nil || *got.CheckedAt != at || got.Summary.Code != "summary.todo" || len(got.Recognised) != 1 || len(got.Todo) != 1 || got.Fine == nil || got.Absent == nil {
		t.Fatalf("%s", raw)
	}
	todo := got.Todo[0]
	if todo.What != "ingress_requests" || todo.State.Code != "state.off" || todo.Why.Code != "ingress.no_metrics" || todo.Missing != "ingress.missing" || todo.How == nil || todo.How.Kind != "command" || todo.How.Code != command {
		t.Errorf("要做的那一样：%s", raw)
	}
	if len(got.Unknown) != 1 || got.Unknown[0].What != "packet_drops" || got.Unknown[0].Text.Code != "drops.unread" {
		t.Errorf("说不出来的单独一类：%s", raw)
	}
	if strings.Contains(raw, environmentCodePrefix+"ingress") {
		t.Errorf("代码共有的开头要去掉：%s", raw)
	}

	if _, err := environmentTool(Deps{}).Call(t.Context(), "c1", allowAll, []byte(`{}`)); err == nil {
		t.Error("没接上时要说没接上")
	}
	if _, err := environmentTool(Deps{Environment: fakeEnvironmentReader{err: envcheck.ErrNoCluster}}).Call(t.Context(), "nowhere", allowAll, []byte(`{}`)); !errors.Is(err, envcheck.ErrNoCluster) {
		t.Errorf("没有这个集群：%v", err)
	}
}

// 说明里列的几种做法与真的给得出的一致
func TestQueryEnvironment_DescribesEveryHow(t *testing.T) {
	tool := environmentTool(Deps{})
	for _, kind := range []string{model.EnvironmentHowCommand, model.EnvironmentHowSetting, model.EnvironmentHowArgument, model.EnvironmentHowEnvVar, model.EnvironmentHowLink, model.EnvironmentHowConfirm} {
		if !strings.Contains(tool.Description(), kind+" ") {
			t.Errorf("说明里没有 %s", kind)
		}
	}
	if allowed := tool.VisibleTo(func(perm string) bool { return perm == toolkit.PermClusterRead }); !allowed {
		t.Error("能看环境体检页的就能用")
	}
}
