package casefile

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model/cluster"
)

// fakeEntryPaths 记下被问到的事件主体与域名，按给定的声明返回一条路径
type fakeEntryPaths struct {
	declared []model.EntryComponentView
	asked    []string
}

func (f *fakeEntryPaths) ForIncident(_ context.Context, clusterID, subject string, probeHosts []string, snap *cluster.ClusterSnapshot) *entrypath.Path {
	f.asked = append(f.asked, clusterID+" "+subject+" "+strings.Join(probeHosts, ","))
	hosts, entry := entrypath.IncidentHosts(subject, probeHosts, snap)
	if !entry {
		return nil
	}
	return &entrypath.Path{Hosts: hosts, Declared: f.declared,
		Gateways: []model.EntryGateway{{Namespace: "gw", Name: "main", ClassName: "class-a", WorkloadUnknown: serviceresolve.GatewayWorkloadNoSelector}}}
}

func entryPathContext(t *testing.T, repo *casefiletest.MockIncidentRepo, paths entrypath.IncidentPaths) *prompts.IncidentPromptContext {
	t.Helper()
	e := &Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{}}
	e.EntryPaths = paths
	ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	return ev.PromptContext(0)
}

// 入口事件：后台分析、深度分析、复盘的上下文多一节「从外面到这个入口经过的组件」；写在消息里，系统提示词逐字不变
func TestContextHasEntryPath(t *testing.T) {
	repo := detectorIncident(string(model.DetectorProbeUnreachable), "shop.example.com")
	paths := &fakeEntryPaths{declared: []model.EntryComponentView{{Namespace: "edge", Kind: "Deployment", Name: "tunnel", Note: "公网流量先经过它"}}}
	pc := entryPathContext(t, repo, paths)

	background := prompts.BuildBackgroundPrompt(pc)
	deep := prompts.BuildAnalysisUserPrompt(pc)
	postmortem := prompts.BuildPostmortemUserPrompt(pc, prompts.PostmortemTimes{}, "", nil)
	for _, want := range []string{"## 从外面到这个入口经过的组件", "shop.example.com", "Deployment edge/tunnel", "公网流量先经过它", "所有从外面进来的入口都经过", "gw/main"} {
		for name, text := range map[string]string{"后台分析": background.User, "深度分析": deep, "复盘": postmortem} {
			if !strings.Contains(text, want) {
				t.Errorf("%s的上下文里应有 %q", name, want)
			}
		}
	}
	if strings.Contains(background.System, "tunnel") || strings.Contains(prompts.BuildAnalysisPrompt(5, "submit_report", prompts.CodeReading{}, nil), "tunnel") {
		t.Error("每起事件不同的内容不进系统提示词")
	}
	if len(paths.asked) != 1 || paths.asked[0] != "c1 shop/ingress/web shop.example.com" {
		t.Errorf("按事件的集群、主体与检测的域名问路径：%v", paths.asked)
	}

	// 清单为空：写明网关之前经过什么没有声明
	empty := entryPathContext(t, repo, &fakeEntryPaths{})
	if text := prompts.BuildBackgroundPrompt(empty).User; !strings.Contains(text, "网关之前经过什么没有声明") {
		t.Errorf("清单为空时应写明没有声明：\n%s", empty.EntryPath)
	}
}

// 不是入口事件：没有这一节
func TestNoEntryPathForOtherIncidents(t *testing.T) {
	pc := entryPathContext(t, casefiletest.SandboxIncident(), &fakeEntryPaths{})
	if pc.EntryPath != "" || strings.Contains(prompts.BuildBackgroundPrompt(pc).User, "从外面到这个入口经过的组件") {
		t.Errorf("其余事件没有这一节：%q", pc.EntryPath)
	}
}
