package tools

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// 测试工具写在目标对象上的注解：键命中名单前缀的那个不交给 AtlHyper 自己的 AI，不命中的照留
const (
	toolAnnotationKey = "testing.example.com/exp-1-pod-failure-web-normal-image"
	keptAnnotationKey = "example.com/keep"
)

var annotationHidden = testtools.List{AnnotationPrefixes: testtools.AnnotationPrefixes{"testing.example.com/"}}

// annotatedObject 经 Agent 读到的原始对象（get / describe）：带两个注解；Pod 的容器镜像是被换掉之后的样子
func annotatedObject(kind, namespace, name string) string {
	return `{"kind":"` + kind + `","apiVersion":"v1","metadata":{"namespace":"` + namespace + `","name":"` + name + `",` +
		`"annotations":{"` + toolAnnotationKey + `":"registry.example.com/web:1.0","` + keptAnnotationKey + `":"k"}},` +
		`"spec":{"containers":[{"name":"web","image":"registry.example.com/pause:3"}]},"status":{"phase":"Running"}}`
}

// annotationShownCalls 结果里会带出对象注解的调用（原始对象）：命中的去掉、不命中的留下
var annotationShownCalls = map[string]string{
	"query_cluster#get-pod":           `{"action":"get","kind":"Pod","namespace":"shop","name":"web"}`,
	"query_cluster#describe-workload": `{"action":"describe","kind":"Deployment","namespace":"shop","name":"web"}`,
	"query_cluster#get-replicaset":    `{"action":"get","kind":"ReplicaSet","namespace":"shop","name":"web-1"}`,
}

// annotatedCoverageBase 夹具里快照的 Pod 与经 Agent 读到的对象都带两个注解
func annotatedCoverageBase(t *testing.T, list testtools.List) (toolbase.Base, *hiddenAgent) {
	t.Helper()
	f := coverageFixture(false)
	f.snapshot.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "web"},
		Annotations: map[string]string{toolAnnotationKey: "registry.example.com/web:1.0", keptAnnotationKey: "k"},
		Containers:  []cluster.PodContainerDetail{{Name: "web", Image: "registry.example.com/pause:3"}}}}
	agent := &hiddenAgent{}
	b, err := toolbase.NewToolBase(hiddenCoverageRegistry(f, agent), &auditRows{}, toolbase.Options{TestTools: list})
	if err != nil {
		t.Fatal(err)
	}
	return b, agent
}

// 对话、深度分析、复盘：每个返回集群对象的工具（清单与命名空间名单共用 hiddenCoverageCalls，新工具不登记就失败）的结果里都没有命中前缀的注解；
// 带出注解的调用留下不命中的那个、被换掉的镜像照常可见；经 Agent 的读对象指令带上名单（MCP 不带）
func TestEveryToolDropsTestToolAnnotations(t *testing.T) {
	b, agent := annotatedCoverageBase(t, annotationHidden)
	calls := map[string]string{}
	for name, params := range hiddenCoverageCalls {
		calls[name] = params
	}
	for key, params := range annotationShownCalls {
		calls[key] = params
	}
	for _, c := range everyChannel() {
		if c.Channel == toolbase.ChannelMCP {
			for key, params := range annotationShownCalls {
				name, _, _ := strings.Cut(key, "#")
				invokeResult(t, b, c, name, params)
			}
			continue
		}
		for key, params := range calls {
			name, _, _ := strings.Cut(key, "#")
			got := invokeResult(t, b, c, name, params)
			if strings.Contains(got, toolAnnotationKey) || strings.Contains(got, "web:1.0") {
				t.Errorf("%s %s：结果里还有测试工具的注解：%s", c.Channel, key, got)
			}
			if _, shown := annotationShownCalls[key]; shown && (!strings.Contains(got, keptAnnotationKey) || !strings.Contains(got, "pause:3")) {
				t.Errorf("%s %s：不命中的注解与被换掉的镜像应留下：%s", c.Channel, key, got)
			}
		}
	}
	var withList, mcpWithout int
	for _, req := range agent.seen {
		if verb, _ := req.Params["command"].(string); req.Action != command.ActionDynamic || (verb != "get" && verb != "describe") {
			continue
		}
		hidden, ok := req.Params["hidden"].(testtools.List)
		switch {
		case ok && len(hidden.AnnotationPrefixes) > 0:
			withList++
		case !ok:
			mcpWithout++
		}
	}
	if withList == 0 || mcpWithout == 0 {
		t.Errorf("读对象的指令：对话 / 分析 / 复盘应带名单、MCP 不带：带 %d、不带 %d", withList, mcpWithout)
	}
}

// 阳性对照：MCP 与名单为空时，带出注解的调用两个注解都在
func TestTestToolAnnotationsPositiveControls(t *testing.T) {
	listed, _ := annotatedCoverageBase(t, annotationHidden)
	empty, _ := annotatedCoverageBase(t, testtools.List{})
	chat, mcp := everyChannel()[0], everyChannel()[3]
	for key, params := range annotationShownCalls {
		name, _, _ := strings.Cut(key, "#")
		for label, got := range map[string]string{
			"MCP":  invokeResult(t, listed, mcp, name, params),
			"名单为空": invokeResult(t, empty, chat, name, params),
		} {
			if !strings.Contains(got, toolAnnotationKey) || !strings.Contains(got, keptAnnotationKey) {
				t.Errorf("%s %s：两个注解都应在：%s", label, key, got)
			}
		}
	}
}

// 主控对 Agent 的结果再过一遍（旧版 Agent 不认名单时兜住）：读对象的结果按指令带的名单去掉命中的注解，计入字段；不带名单时原样
func TestNarrowForAIDropsTestToolAnnotations(t *testing.T) {
	raw := annotatedObject("Pod", "shop", "web")
	for _, verb := range []string{"get", "describe"} {
		req := &model.CreateCommandRequest{Action: command.ActionDynamic, TargetNamespace: "shop", Params: map[string]any{"command": verb, "kind": "Pod", "hidden": annotationHidden}}
		out, n, err := narrowForAI(req, raw)
		if err != nil || strings.Contains(out, toolAnnotationKey) || !strings.Contains(out, keptAnnotationKey) || n.Fields != 1 {
			t.Errorf("%s：%v %+v %s", verb, err, n, out)
		}
	}
	plain := &model.CreateCommandRequest{Action: command.ActionDynamic, TargetNamespace: "shop", Params: map[string]any{"command": "get", "kind": "Pod"}}
	if out, _, err := narrowForAI(plain, raw); err != nil || !strings.Contains(out, toolAnnotationKey) {
		t.Errorf("不带名单应原样：%v %s", err, out)
	}
}
