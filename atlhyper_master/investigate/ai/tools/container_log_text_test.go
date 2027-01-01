package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/agentquery/agentquerytest"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model/command"
)

func searchLogs(t *testing.T, allow toolkit.PermissionCheck) (out string, inv *toolkit.Invocation, station *agentquerytest.Station) {
	t.Helper()
	station = &agentquerytest.Station{}
	reg := toolkit.NewRegistry()
	reg.Register(observeTools(Deps{Commands: station, ToolTimeout: time.Second})...)
	tool, _ := reg.Lookup("query_logs")
	inv = testInvocation()
	inv.Allow, inv.Ceiling = allow, toolkit.S1Content
	out, err := tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allow, []byte(`{"query":"`+agentquerytest.Word+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	return out, inv, station
}

// 查日志的人没有 pod.logs.read（1 级的对话、1 级的服务账号）：查询里就只要应用日志，结果里说明另有几条容器日志没给，
// 免得模型说成「没有日志」
func TestQueryLogs_ContainerLogsNeedPodLogsRead(t *testing.T) {
	out, inv, station := searchLogs(t, func(p string) bool { return p != toolkit.PermPodLogsRead })
	if seen := station.Seen(); len(seen) != 1 || seen[0].Kind != command.LogKindApp {
		t.Errorf("查询里就要排除：%+v", seen)
	}
	var got struct {
		Total               int64 `json:"total"`
		ContainerLogsHidden int64 `json:"containerLogsHidden"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	if strings.Contains(out, agentquerytest.ContainerBody) || !strings.Contains(out, agentquerytest.AppBody) || got.Total != 1 || got.ContainerLogsHidden != 1 {
		t.Errorf("结果：%s", out)
	}
	if len(inv.Included()) != 0 {
		t.Errorf("没带容器日志：%v", inv.Included())
	}
}

// 有 pod.logs.read（运维以上的对话、自动调查按报告读者那一级）：容器日志交给模型；库里与调查步骤里存的那一份不带它的正文
// （与直接读 Pod 日志同一条规则），审计记下带了哪一类
func TestQueryLogs_ContainerLogTextNotStored(t *testing.T) {
	out, inv, station := searchLogs(t, allowAll)
	if seen := station.Seen(); len(seen) != 1 || seen[0].Kind != command.LogKindAll {
		t.Errorf("两类都要：%+v", seen)
	}
	forModel, stored, ok := toolkit.SplitStored(out)
	if !ok {
		t.Fatalf("带容器日志的结果要分成给模型的与存库的两份：%s", out)
	}
	if !strings.Contains(forModel, agentquerytest.ContainerBody) || !strings.Contains(forModel, agentquerytest.AppBody) || strings.Contains(forModel, "containerLogsHidden") {
		t.Errorf("给模型的：%s", forModel)
	}
	if strings.Contains(stored, agentquerytest.ContainerBody) || !strings.Contains(stored, agentquerytest.AppBody) || !strings.Contains(stored, logsNotStoredText) || !strings.Contains(stored, "db-0") {
		t.Errorf("存库的留着应用日志与是哪个 Pod 打的，去掉容器日志的正文：%s", stored)
	}
	if !slices.Contains(inv.Included(), toolkit.LabelContainerLogs) {
		t.Errorf("审计要写带了容器日志：%v", inv.Included())
	}
}
