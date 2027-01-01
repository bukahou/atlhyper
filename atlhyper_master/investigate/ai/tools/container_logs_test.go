package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/command"
)

// containerLogCallers 四个通道（含没人在场的自动深度分析与自动复盘），都有读 Pod 日志的权限
func containerLogCallers() []toolbase.Caller {
	callers := everyChannel()
	callers = append(callers, toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelPostmortem, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")})
	return callers
}

// 容器日志是内容档：四个通道都执行，走网页看 Pod 日志的同一条指令；上一次运行带 Previous；
// 正文照旧过兜底遮挡；留存只存占位；审计记读了哪个 Pod、参数里有没有上一次运行
func TestContainerLogsReadOnEveryChannel(t *testing.T) {
	for _, caller := range containerLogCallers() {
		runner := &recordingRunner{result: &command.Result{Success: true, Output: "boot\nAuthorization: Bearer xxxxxxxxxxxxxxxx\nout of memory\n"}}
		b, audit := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second})
		params := `{"action":"get_logs","kind":"Pod","namespace":"shop","name":"web-1","container":"app","previous":true,"tail_lines":150}`
		res, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", CallID: "x", Name: "query_cluster", Params: params})
		if err != nil {
			t.Fatalf("%s %s：应读得到，得到 %v", caller.Channel, caller.Actor.Kind, err)
		}
		if len(runner.reqs) != 1 {
			t.Fatalf("%s：应下发一条指令：%d", caller.Channel, len(runner.reqs))
		}
		req := runner.reqs[0]
		var logs command.GetLogsParams
		if err := command.ParseParams(req.Params, &logs); err != nil {
			t.Fatal(err)
		}
		if req.Action != command.ActionGetLogs || !logs.Previous || logs.TailLines != 150 || logs.Container != "app" ||
			req.TargetKind != "Pod" || req.TargetNamespace != "shop" || req.TargetName != "web-1" {
			t.Errorf("%s：指令 %+v 参数 %+v", caller.Channel, req, logs)
		}
		if res.Access != (toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S1Content}) || res.Label != toolkit.LabelContainerLogs {
			t.Errorf("%s：档 %+v 键 %q", caller.Channel, res.Access, res.Label)
		}
		if !strings.Contains(res.ForModel, "out of memory") || strings.Contains(res.ForModel, "xxxxxxxxxxxxxxxx") || len(res.Redactions) == 0 {
			t.Errorf("%s：正文要交给模型、疑似凭据换成占位：%q %+v", caller.Channel, res.ForModel, res.Redactions)
		}
		if res.Keep.Store {
			t.Errorf("%s：容器日志的正文不落库，只存占位：%+v", caller.Channel, res.Keep)
		}
		stored := res.Stored(time.Now())
		if stored.Content != "" || stored.Withheld == nil || stored.Withheld.Reason != toolbase.WithheldSensitivity || stored.Withheld.Label != toolkit.LabelContainerLogs {
			t.Errorf("%s：存下的样子 %+v", caller.Channel, stored)
		}
		if len(audit.rows) != 1 || !audit.rows[0].Success || audit.rows[0].Target == nil || audit.rows[0].Target.Name != "web-1" ||
			!strings.Contains(audit.rows[0].RequestBody, `"previous":true`) || !strings.Contains(audit.rows[0].RequestBody, `"label":"container_logs"`) {
			t.Errorf("%s：审计 %+v", caller.Channel, audit.rows)
		}
		if strings.Contains(audit.rows[0].RequestBody, "out of memory") {
			t.Errorf("%s：审计里不记正文", caller.Channel)
		}
		if caller.Actor.Kind == toolbase.ActorSystem && audit.rows[0].Username != toolbase.SystemName {
			t.Errorf("%s：自动的那一次审计里记 AtlHyper 自己：%q", caller.Channel, audit.rows[0].Username)
		}
	}
}

// 权限要求不变：没有读 Pod 日志的权限（1 级对话、0 / 1 级服务账号）→ 权限不足，不下发；有权限 → 执行。两种都记审计
func TestContainerLogsNeedPodLogsPermission(t *testing.T) {
	params := `{"action":"get_logs","kind":"Pod","namespace":"shop","name":"web-1","previous":true}`
	for _, caller := range everyChannel() {
		runner := &recordingRunner{result: &command.Result{Success: true, Output: "line"}}
		b, audit := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second})
		noLogs := caller
		noLogs.Allow = func(p string) bool { return p != toolkit.PermPodLogsRead }
		_, err := b.Invoke(context.Background(), noLogs, toolbase.Call{ClusterID: "c1", Name: "query_cluster", Params: params})
		if !errors.Is(err, toolkit.ErrPermissionDenied) || errors.Is(err, toolbase.ErrWithheld) || !strings.Contains(err.Error(), toolkit.PermPodLogsRead) {
			t.Errorf("%s 没权限：%v", caller.Channel, err)
		}
		if len(runner.reqs) != 0 {
			t.Errorf("%s：没权限不该下发", caller.Channel)
		}
		if _, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_cluster", Params: params}); err != nil {
			t.Errorf("%s 有权限：%v", caller.Channel, err)
		}
		if len(audit.rows) != 2 || audit.rows[0].ErrorMessage != toolbase.CodePermissionDenied || !audit.rows[1].Success {
			t.Errorf("%s 审计：%+v", caller.Channel, audit.rows)
		}
	}
}

// 给 AI 的行数上限 200 行（不填为 100）：超过的在执行前按参数不合格退回
func TestContainerLogsTailLimit(t *testing.T) {
	runner := &recordingRunner{result: &command.Result{Success: true, Output: "line"}}
	b, _ := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second})
	caller := everyChannel()[0]
	_, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_cluster",
		Params: `{"action":"get_logs","kind":"Pod","namespace":"shop","name":"web-1","tail_lines":201}`})
	if !errors.Is(err, toolkit.ErrInvalidParams) || len(runner.reqs) != 0 {
		t.Errorf("201 行应退回：%v（下发 %d）", err, len(runner.reqs))
	}
	if _, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_cluster",
		Params: `{"action":"get_logs","kind":"Pod","namespace":"shop","name":"web-1"}`}); err != nil {
		t.Fatal(err)
	}
	var logs command.GetLogsParams
	_ = command.ParseParams(runner.reqs[0].Params, &logs)
	if logs.TailLines != defaultTailLines || logs.Previous {
		t.Errorf("不填：%+v", logs)
	}
}

// 清单：四个通道都有读容器日志与它的参数（含上一次运行）；只剩 ConfigMap 内容拿不到，说明里不再写容器日志拿不到
func TestDefinitionsOfferContainerLogs(t *testing.T) {
	b, _ := ceilingBase(t, Deps{})
	for _, caller := range everyChannel() {
		def, s := queryClusterDef(t, b.Definitions(caller))
		if !slices.Contains(s.Properties["action"].Enum, "get_logs") || slices.Contains(s.Properties["action"].Enum, "get_configmap") {
			t.Errorf("%s：枚举 %v", caller.Channel, s.Properties["action"].Enum)
		}
		for _, p := range []string{"container", "tail_lines", "previous"} {
			if _, ok := s.Properties[p]; !ok {
				t.Errorf("%s：读容器日志的参数 %s 要在", caller.Channel, p)
			}
		}
		if !strings.Contains(def.Description, "这里拿不到（不交给 AI）：ConfigMap 内容。") || strings.Contains(def.Description, "容器日志、") {
			t.Errorf("%s 的说明：%s", caller.Channel, def.Description)
		}
		var raw struct {
			Properties map[string]struct {
				Maximum *float64 `json:"maximum"`
			} `json:"properties"`
		}
		_ = json.Unmarshal(def.Parameters, &raw)
		if m := raw.Properties["tail_lines"].Maximum; m == nil || *m != 200 {
			t.Errorf("%s：tail_lines 上限 %v", caller.Channel, m)
		}
	}
}
