package toolbase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/testtools"
)

var testHidden = testtools.List{Namespaces: testtools.Namespaces{"example-testing"}, EventAPIPrefixes: testtools.EventAPIPrefixes{"testing.example.com/"}}

type lookupParams struct {
	Namespace string `json:"namespace,omitempty" jsonschema:"命名空间"`
	Name      string `json:"name,omitempty" jsonschema:"名字"`
	Whole     bool   `json:"whole,omitempty" jsonschema:"返回单个对象"`
}

// hiddenListResult 一份混着名单命名空间的结果：各种写法的命名空间字段、实体键、服务键、事件来源、按命名空间做键的表、命名空间名的数组
const hiddenListResult = `{"items":[
 {"namespace":"shop","name":"web"},
 {"namespace":"example-testing","name":"tool-a"},
 {"subjectNamespace":"example-testing","id":"inc-x"},
 {"entityKey":"example-testing/pod/tool-b"},
 {"serviceKey":"example-testing/tool-c"},
 {"metadata":{"namespace":"example-testing","name":"tool-d"}},
 {"involvedObject":{"kind":"PodFault","namespace":"shop","name":"f","apiVersion":"testing.example.com/v1"},"reason":"Applied"},
 {"involvedObject":{"kind":"Pod","namespace":"shop","name":"web","apiVersion":"v1"},"reason":"BackOff"},
 {"subject":{"namespace":"example-testing","name":"tool-e"}}],
 "byNamespace":{"shop":3,"example-testing":2},
 "namespaces":["shop","example-testing"],
 "members":["shop/pod/web","example-testing/pod/tool-f"]}`

func hiddenTools(t *testing.T) *toolkit.Registry {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[lookupParams]{
		Name: "lookup", Description: "查", Permission: "base.read", Sensitivity: toolkit.S0Shape,
		Refs: func(p lookupParams) []toolkit.Ref {
			if p.Namespace == "" {
				return nil
			}
			return []toolkit.Ref{{Kind: toolkit.RefPod, Namespace: p.Namespace, Name: p.Name}}
		},
		Handler: func(ctx context.Context, _ string, p lookupParams) (string, error) {
			if p.Whole {
				return `{"namespace":"example-testing","name":"tool-a","status":"Running"}`, nil
			}
			if p.Name != "" {
				return `{"namespace":"` + p.Namespace + `","name":"` + p.Name + `"}`, nil
			}
			return hiddenListResult, nil
		},
	}))
	return reg
}

func hiddenBase(t *testing.T, l testtools.List) Base {
	t.Helper()
	b, err := NewToolBase(hiddenTools(t), &memAudit{}, Options{TestTools: l})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 对话、深度分析、复盘看不到名单命名空间里的对象与来源命中的事件；同一结果里名单外的照留（阳性对照）
func TestInvokeHidesTestToolNamespacesFromAI(t *testing.T) {
	b := hiddenBase(t, testHidden)
	for _, ch := range []Channel{ChannelChat, ChannelAnalysis, ChannelPostmortem} {
		res, err := b.Invoke(context.Background(), Caller{Actor: user7, Channel: ch, Allow: allowAll}, Call{Name: "lookup", Params: `{}`})
		if err != nil {
			t.Fatalf("%s: %v", ch, err)
		}
		for _, leaked := range []string{"example-testing", "tool-", "Applied"} {
			if strings.Contains(res.ForModel, leaked) {
				t.Errorf("%s：结果里还有 %q：%s", ch, leaked, res.ForModel)
			}
		}
		for _, kept := range []string{`"web"`, "BackOff", `"shop":3`, "shop/pod/web"} {
			if !strings.Contains(res.ForModel, kept) {
				t.Errorf("%s：名单外的 %q 不该去掉：%s", ch, kept, res.ForModel)
			}
		}
	}
}

// MCP（外部客户端，用户自己用的）不过滤；名单为空时各通道都看得到
func TestInvokeKeepsTestToolNamespacesForMCPAndEmptyList(t *testing.T) {
	mcp := Caller{Actor: Actor{Kind: ActorServiceAccount, UserID: 9, Name: "chatbot", Level: 1}, Channel: ChannelMCP, Allow: allowAll}
	res, err := hiddenBase(t, testHidden).Invoke(context.Background(), mcp, Call{Name: "lookup", Params: `{}`})
	if err != nil || res.ForModel != hiddenListResult {
		t.Fatalf("MCP 应原样拿到：%v %s", err, res.ForModel)
	}
	if _, err := hiddenBase(t, testHidden).Invoke(context.Background(), mcp, Call{Name: "lookup", Params: `{"namespace":"example-testing","name":"tool-a"}`}); err != nil {
		t.Fatalf("MCP 点名查应照常：%v", err)
	}
	empty := hiddenBase(t, testtools.List{})
	for _, ch := range []Channel{ChannelChat, ChannelAnalysis, ChannelPostmortem, ChannelMCP} {
		res, err := empty.Invoke(context.Background(), Caller{Actor: user7, Channel: ch, Allow: allowAll}, Call{Name: "lookup", Params: `{}`})
		if err != nil || res.ForModel != hiddenListResult {
			t.Fatalf("%s：空名单应原样：%v %s", ch, err, res.ForModel)
		}
	}
}

// 直接点名查名单命名空间里的对象（参数里的对象、或结果本身就是那个对象）：与查不到同样的回答，⛔ 不说被隐藏
func TestInvokeNamedHiddenObjectIsNotFound(t *testing.T) {
	b := hiddenBase(t, testHidden)
	chat := Caller{Actor: user7, Channel: ChannelChat, Allow: allowAll}
	for _, params := range []string{`{"namespace":"example-testing","name":"tool-a"}`, `{"whole":true}`} {
		res, err := b.Invoke(context.Background(), chat, Call{Name: "lookup", Params: params})
		if !errors.Is(err, toolkit.ErrNotFound) || res != nil {
			t.Fatalf("%s：应按查不到回答：%v %+v", params, err, res)
		}
		for _, word := range []string{"隐藏", "名单", "测试"} {
			if strings.Contains(err.Error(), word) {
				t.Errorf("%s：回答不应透露名单：%v", params, err)
			}
		}
	}
	// 阳性对照：名单外的对象照常
	if res, err := b.Invoke(context.Background(), chat, Call{Name: "lookup", Params: `{"namespace":"shop","name":"web"}`}); err != nil || !strings.Contains(res.ForModel, "web") {
		t.Fatalf("名单外的点名查应照常：%v", err)
	}
}

// 经 Agent 的工具从 Invocation 拿到这一次要藏的名单（MCP 为空）
func TestInvocationCarriesHiddenList(t *testing.T) {
	for ch, want := range map[Channel]bool{ChannelChat: true, ChannelAnalysis: true, ChannelPostmortem: true, ChannelMCP: false, "elsewhere": true} {
		inv := invocationOf(Caller{Actor: user7, Channel: ch}, policyOf(ch), testHidden)
		if got := inv.Hidden.HasNamespace("example-testing"); got != want {
			t.Errorf("%s：Invocation 带名单 = %v，应为 %v", ch, got, want)
		}
	}
}

// annotatedResult 一份带注解的结果：一个键命中名单的注解前缀、一个不命中；容器镜像是被换掉之后的样子
const annotatedResult = `{"kind":"Pod","metadata":{"namespace":"shop","name":"web","annotations":{"testing.example.com/exp-1-pod-failure-web-normal-image":"registry.example.com/web:1.0","example.com/keep":"k"}},"spec":{"containers":[{"name":"web","image":"registry.example.com/pause:3"}]}}`

func annotatedBase(t *testing.T, l testtools.List) Base {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[lookupParams]{
		Name: "lookup", Description: "查", Permission: "base.read", Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, lookupParams) (string, error) { return annotatedResult, nil },
	}))
	b, err := NewToolBase(reg, &memAudit{}, Options{TestTools: l})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 名单里的注解前缀：对话、深度分析、复盘拿到的对象上没有命中的注解（计入收窄的字段数），不命中的注解与被换掉的镜像照留；
// MCP 与名单为空时两个注解都在（阳性对照）
func TestInvokeDropsTestToolAnnotations(t *testing.T) {
	l := testtools.List{AnnotationPrefixes: testtools.AnnotationPrefixes{"testing.example.com/"}}
	b := annotatedBase(t, l)
	for _, ch := range []Channel{ChannelChat, ChannelAnalysis, ChannelPostmortem} {
		res, err := b.Invoke(context.Background(), Caller{Actor: user7, Channel: ch, Allow: allowAll}, Call{Name: "lookup", Params: `{}`})
		if err != nil {
			t.Fatalf("%s: %v", ch, err)
		}
		if strings.Contains(res.ForModel, "normal-image") || strings.Contains(res.ForModel, "web:1.0") {
			t.Errorf("%s：命中的注解还在：%s", ch, res.ForModel)
		}
		if !strings.Contains(res.ForModel, "example.com/keep") || !strings.Contains(res.ForModel, "pause:3") {
			t.Errorf("%s：不命中的注解与镜像不该去掉：%s", ch, res.ForModel)
		}
		if res.Narrowed.Fields != 1 || res.Narrowed.Rows != 0 {
			t.Errorf("%s：去掉的注解计入字段：%+v", ch, res.Narrowed)
		}
	}
	mcp := Caller{Actor: Actor{Kind: ActorServiceAccount, UserID: 9, Name: "chatbot", Level: 1}, Channel: ChannelMCP, Allow: allowAll}
	if res, err := b.Invoke(context.Background(), mcp, Call{Name: "lookup", Params: `{}`}); err != nil || res.ForModel != annotatedResult {
		t.Fatalf("MCP 应原样拿到：%v", err)
	}
	empty := annotatedBase(t, testtools.List{})
	if res, err := empty.Invoke(context.Background(), Caller{Actor: user7, Channel: ChannelChat, Allow: allowAll}, Call{Name: "lookup", Params: `{}`}); err != nil || res.ForModel != annotatedResult {
		t.Fatalf("名单为空应原样：%v", err)
	}
}
