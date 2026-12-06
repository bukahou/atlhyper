package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

type auditRows struct {
	mu   sync.Mutex
	rows []*database.AuditLog
}

func (a *auditRows) Create(_ context.Context, e *database.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rows = append(a.rows, e)
	return nil
}

func allowEverything(string) bool { return true }

// everyChannel 现在登记的四个通道（每个都按一个有全部权限的调用者）
func everyChannel() []toolbase.Caller {
	user := toolbase.UserActor(7, "alice", 2)
	return []toolbase.Caller{
		{Actor: user, Channel: toolbase.ChannelChat, Allow: allowEverything, Via: toolbase.ViaConversation(1)},
		{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")},
		{Actor: user, Channel: toolbase.ChannelPostmortem, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")},
		{Actor: toolbase.Actor{Kind: toolbase.ActorServiceAccount, UserID: 9, Name: "svc", Level: 2}, Channel: toolbase.ChannelMCP, Allow: allowEverything, Via: toolbase.ViaToken(3)},
	}
}

type fakeConfigMaps struct{ detail *model.ConfigMapDetail }

func (f fakeConfigMaps) GetConfigMapDetail(_ context.Context, _, namespace, name string) (*model.ConfigMapDetail, error) {
	if f.detail == nil || f.detail.Namespace != namespace || f.detail.Name != name {
		return nil, nil
	}
	return f.detail, nil
}

func ceilingBase(t *testing.T, d Deps) (toolbase.Base, *auditRows) {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(queryClusterTool(d))
	audit := &auditRows{}
	b, err := toolbase.NewToolBase(reg, audit, toolbase.Options{ContentRetention: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return b, audit
}

// 凭据档的三种用法在四个通道上都不执行：回「不交给 AI」（原因、哪一类、改看什么、到资源页哪个对象去看），Agent 没收到指令，审计有失败行
func TestInvokeWithholdsS2OnEveryChannel(t *testing.T) {
	usages := []struct {
		params string
		label  string
		view   model.AIToolViewAt
	}{
		{`{"action":"get_logs","kind":"Pod","namespace":"shop","name":"web-1"}`, toolkit.LabelContainerLogs, model.AIToolViewAt{Kind: "pod", Namespace: "shop", Name: "web-1"}},
		{`{"action":"get_configmap","kind":"ConfigMap","namespace":"shop","name":"web-config"}`, toolkit.LabelConfigMapData, model.AIToolViewAt{Kind: "configmap", Namespace: "shop", Name: "web-config"}},
		{`{"action":"get","kind":"ConfigMap","namespace":"shop","name":"web-config"}`, toolkit.LabelConfigMapData, model.AIToolViewAt{Kind: "configmap", Namespace: "shop", Name: "web-config"}},
	}
	for _, caller := range everyChannel() {
		for _, u := range usages {
			runner := &recordingRunner{result: nil}
			b, audit := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second})
			res, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", CallID: "x", Name: "query_cluster", Params: u.params})
			var held *toolbase.WithheldError
			if !errors.As(err, &held) || !errors.Is(err, toolbase.ErrWithheld) {
				t.Errorf("%s %s：应不交给 AI，得到 res=%v err=%v", caller.Channel, u.params, res != nil, err)
				continue
			}
			if held.Reason != toolbase.WithheldCeiling || held.Label != u.label || held.Instead == "" || held.ViewAt == nil || *held.ViewAt != u.view {
				t.Errorf("%s %s：%+v", caller.Channel, u.params, held)
			}
			if held.Access.Sensitivity != toolkit.S2Credential {
				t.Errorf("%s：占位要带被拦下的档：%+v", caller.Channel, held.Access)
			}
			if !strings.Contains(err.Error(), "不交给 AI") || !strings.Contains(err.Error(), toolkit.LabelName(u.label)) || !strings.Contains(err.Error(), held.Instead) {
				t.Errorf("%s：给模型的话 %q", caller.Channel, err.Error())
			}
			if len(runner.reqs) != 0 {
				t.Errorf("%s %s：被拦下的调用不该下发指令", caller.Channel, u.params)
			}
			if len(audit.rows) != 1 || audit.rows[0].Success || audit.rows[0].ErrorMessage != toolbase.CodeWithheld || audit.rows[0].StatusCode != 403 {
				t.Errorf("%s：审计要有失败行：%+v", caller.Channel, audit.rows)
			}
		}
	}
}

// 权限在前：没有读容器日志的权限 → 权限不足（不是不交给 AI）；有权限 → 不交给 AI。两种都记审计
func TestInvokeChecksPermissionBeforeCeiling(t *testing.T) {
	params := `{"action":"get_logs","kind":"Pod","namespace":"shop","name":"web-1"}`
	for _, caller := range everyChannel() {
		runner := &recordingRunner{}
		b, audit := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second})
		noLogs := caller
		noLogs.Allow = func(p string) bool { return p != toolkit.PermPodLogsRead }
		_, err := b.Invoke(context.Background(), noLogs, toolbase.Call{ClusterID: "c1", Name: "query_cluster", Params: params})
		if !errors.Is(err, toolkit.ErrPermissionDenied) || errors.Is(err, toolbase.ErrWithheld) {
			t.Errorf("%s 没权限：%v", caller.Channel, err)
		}
		_, err = b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_cluster", Params: params})
		if !errors.Is(err, toolbase.ErrWithheld) {
			t.Errorf("%s 有权限：%v", caller.Channel, err)
		}
		if len(audit.rows) != 2 || audit.rows[0].ErrorMessage != toolbase.CodePermissionDenied || audit.rows[1].ErrorMessage != toolbase.CodeWithheld {
			t.Errorf("%s 审计：%+v", caller.Channel, audit.rows)
		}
		if len(runner.reqs) != 0 {
			t.Errorf("%s：两次都不该下发", caller.Channel)
		}
	}
}

type schemaView struct {
	Properties map[string]struct {
		Enum []string `json:"enum"`
	} `json:"properties"`
	Required []string `json:"required"`
}

func queryClusterDef(t *testing.T, defs []llm.ToolDefinition) (llm.ToolDefinition, schemaView) {
	t.Helper()
	for _, d := range defs {
		if d.Name == "query_cluster" {
			var s schemaView
			if err := json.Unmarshal(d.Parameters, &s); err != nil {
				t.Fatal(err)
			}
			return d, s
		}
	}
	t.Fatal("清单里没有 query_cluster")
	return llm.ToolDefinition{}, schemaView{}
}

// 给模型与 MCP 的清单：读容器日志、读 ConfigMap 内容两个动作从枚举里拿掉，只配读容器日志用的参数一起拿掉；说明末尾写明拿不到什么、改看什么
func TestDefinitionsDropWithheldEnumValues(t *testing.T) {
	b, _ := ceilingBase(t, Deps{})
	for _, caller := range everyChannel() {
		def, s := queryClusterDef(t, b.Definitions(caller))
		actions := s.Properties["action"].Enum
		for _, gone := range []string{"get_logs", "get_configmap"} {
			if slices.Contains(actions, gone) {
				t.Errorf("%s：枚举里还有 %s：%v", caller.Channel, gone, actions)
			}
		}
		for _, kept := range []string{"get", "list", "describe", "get_events"} {
			if !slices.Contains(actions, kept) {
				t.Errorf("%s：枚举里少了 %s：%v", caller.Channel, kept, actions)
			}
		}
		if !slices.Contains(s.Properties["kind"].Enum, "ConfigMap") {
			t.Errorf("%s：describe ConfigMap 可用，kind 里要留 ConfigMap", caller.Channel)
		}
		for _, p := range []string{"container", "tail_lines"} {
			if _, ok := s.Properties[p]; ok {
				t.Errorf("%s：只配读容器日志的参数 %s 应拿掉", caller.Channel, p)
			}
		}
		if !strings.Contains(def.Description, "这里拿不到（不交给 AI）：容器日志、ConfigMap 内容。") ||
			!strings.Contains(def.Description, insteadOfContainerLogs) || !strings.Contains(def.Description, insteadOfConfigMapData) {
			t.Errorf("%s 的说明：%s", caller.Channel, def.Description)
		}
	}
}

// 同一个调用方两次渲染逐字相同；四个通道上限相同，清单也相同（提示词缓存）
func TestDefinitionStable(t *testing.T) {
	b, _ := ceilingBase(t, Deps{})
	var first []byte
	for _, caller := range everyChannel() {
		if def, _ := queryClusterDef(t, b.Definitions(caller)); !strings.Contains(def.Description, "这里拿不到") {
			t.Fatalf("%s：说明里没有渲染出「这里拿不到」，稳定性无从谈起", caller.Channel)
		}
		one, _ := json.Marshal(b.Definitions(caller))
		two, _ := json.Marshal(b.Definitions(caller))
		if string(one) != string(two) {
			t.Fatalf("%s：两次渲染不同", caller.Channel)
		}
		if first == nil {
			first = one
		} else if string(first) != string(one) {
			t.Errorf("%s 的清单与对话的不同", caller.Channel)
		}
	}
}

// 没有被拦下的用法时，清单里的定义就是工具自己的定义（说明、参数逐字不变）
func TestDefinitionForNoWithheldIsDefinition(t *testing.T) {
	for _, tool := range catalog() {
		full, plain := tool.DefinitionFor(toolkit.S2Credential), tool.Definition()
		if full.Description != plain.Description || string(full.Parameters) != string(plain.Parameters) {
			t.Errorf("%s：上限放到凭据档时定义变了", tool.Name())
		}
	}
}

// describe ConfigMap 是形状：与页面 ConfigMap 详情同一份（键、每个键多大、谁在用、最近一次改动），不经 Agent、不含内容
func TestDescribeConfigMapIsShape(t *testing.T) {
	last := "2026-12-06T01:02:03Z"
	detail := &model.ConfigMapDetail{Name: "web-config", Namespace: "shop", Keys: []string{"app.yaml", "LOG_LEVEL"},
		KeySizes: []model.ConfigMapKeySize{{Key: "LOG_LEVEL", Bytes: 4}, {Key: "app.yaml", Bytes: 1200}},
		LastChange: &last, UsedBy: []model.DetailRef{{Kind: "deployment", Namespace: "shop", Name: "web"}}, CreatedAt: "2026-12-01T00:00:00Z"}
	runner := &recordingRunner{}
	b, _ := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second, ConfigMaps: fakeConfigMaps{detail: detail}})
	for _, caller := range everyChannel() {
		zero := caller
		zero.Allow = func(p string) bool { return p == toolkit.PermWorkloadEnvRead || p == toolkit.PermClusterRead }
		res, err := b.Invoke(context.Background(), zero, toolbase.Call{ClusterID: "c1", Name: "query_cluster",
			Params: `{"action":"describe","kind":"ConfigMap","namespace":"shop","name":"web-config"}`})
		if err != nil {
			t.Fatalf("%s：%v", caller.Channel, err)
		}
		page, _ := json.Marshal(detail)
		if res.ForModel != string(page) || !strings.Contains(res.ForModel, `"keySizes":[{"key":"LOG_LEVEL","bytes":4,"binary":false}`) {
			t.Errorf("%s：与页面不是同一份（带每个键的大小）：\n%s\n%s", caller.Channel, res.ForModel, page)
		}
		if res.Access != (toolkit.Access{Permission: toolkit.PermClusterRead, Sensitivity: toolkit.S0Shape}) {
			t.Errorf("%s：档 %+v", caller.Channel, res.Access)
		}
	}
	if len(runner.reqs) != 0 {
		t.Error("describe ConfigMap 不经 Agent")
	}
	_, err := b.Invoke(context.Background(), everyChannel()[0], toolbase.Call{ClusterID: "c1", Name: "query_cluster",
		Params: `{"action":"describe","kind":"ConfigMap","namespace":"shop","name":"gone"}`})
	if !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("查不到：%v", err)
	}
}

// 替代办法里点名的动作都在这个上限下可用（⛔ 不把模型引到另一个被拦下的动作）
func TestInsteadNamesAvailableActions(t *testing.T) {
	b, _ := ceilingBase(t, Deps{})
	_, s := queryClusterDef(t, b.Definitions(everyChannel()[0]))
	available := s.Properties["action"].Enum
	for _, c := range queryClusterTool(Deps{}).Cases() {
		if c.Access.Sensitivity != toolkit.S2Credential {
			continue
		}
		if c.Instead == "" {
			t.Errorf("%v：凭据档的用法要写替代办法", c.When)
		}
		for _, action := range queryClusterActions {
			if strings.Contains(c.Instead, action) && !slices.Contains(available, action) {
				t.Errorf("%v 的替代办法点名了用不了的 %s", c.When, action)
			}
		}
	}
}

// 读 Pod 的原始对象：容器终止信息里的文字是凭据档（容器可以把日志尾部写成终止信息），交给模型前去掉；原因、退出码照给（阳性对照）
func TestGetPodDropsTerminationMessage(t *testing.T) {
	pod := `{"kind":"Pod","metadata":{"name":"web-1","namespace":"shop"},"status":{
		"containerStatuses":[{"name":"app","restartCount":3,
			"state":{"terminated":{"reason":"Error","exitCode":1,"message":"<REDACTED>-state-tail"}},
			"lastState":{"terminated":{"reason":"OOMKilled","exitCode":137,"message":"<REDACTED>-last-tail"}}}],
		"initContainerStatuses":[{"name":"init","lastState":{"terminated":{"reason":"Completed","exitCode":0,"message":"<REDACTED>-init-tail"}}}]}}`
	runner := &recordingRunner{result: &command.Result{Success: true, Output: pod}}
	b, _ := ceilingBase(t, Deps{Commands: runner, ToolTimeout: time.Second})
	res, err := b.Invoke(context.Background(), everyChannel()[0], toolbase.Call{ClusterID: "c1", Name: "query_cluster",
		Params: `{"action":"get","kind":"Pod","namespace":"shop","name":"web-1"}`})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.ForModel, "OOMKilled") || !strings.Contains(res.ForModel, "137") || !strings.Contains(res.ForModel, "restartCount") {
		t.Fatalf("阳性对照：原因、退出码、重启次数要在：%s", res.ForModel)
	}
	if strings.Contains(res.ForModel, "<REDACTED>") {
		t.Errorf("终止信息的文字交给了模型：%s", res.ForModel)
	}
	runner.result = &command.Result{Success: true, Output: "not json"}
	if _, err := b.Invoke(context.Background(), everyChannel()[0], toolbase.Call{ClusterID: "c1", Name: "query_cluster",
		Params: `{"action":"get","kind":"Pod","namespace":"shop","name":"web-1"}`}); err == nil {
		t.Error("解析不了时报错（⛔ 不原样交出）")
	}
}

// 上限是内容档以后，前几批按字段给的内容（错误样例与堆栈、被调的路径、样例日志）在四个通道上仍按调用者的权限给
func TestContentFieldsStillByPermission(t *testing.T) {
	for _, caller := range everyChannel() {
		f := newQuestionFixture()
		errs := &fixtureErrors{f: f, detail: &model.ErrorGroupDetail{Group: f.errors.Items[0]}}
		reg := toolkit.NewRegistry()
		reg.Register(errorsTool(Deps{Errors: errs}))
		b, err := toolbase.NewToolBase(reg, &auditRows{}, toolbase.Options{})
		if err != nil {
			t.Fatal(err)
		}
		call := toolbase.Call{ClusterID: "c1", Name: "query_errors", Params: `{"action":"detail","fingerprint":"0123456789abcdef"}`}
		if _, err := b.Invoke(context.Background(), caller, call); err != nil {
			t.Fatalf("%s：%v", caller.Channel, err)
		}
		noContent := caller
		noContent.Allow = func(p string) bool { return p != toolkit.PermTracesRead && p != toolkit.PermLogsRead }
		if _, err := b.Invoke(context.Background(), noContent, call); err != nil {
			t.Fatalf("%s：%v", caller.Channel, err)
		}
		if len(errs.detailQ) != 2 || !errs.detailQ[0].CanReadContent || !errs.detailQ[0].CanReadLogs || errs.detailQ[1].CanReadContent || errs.detailQ[1].CanReadLogs {
			t.Errorf("%s：有权限给、没权限不给：%+v", caller.Channel, errs.detailQ)
		}
	}
}
