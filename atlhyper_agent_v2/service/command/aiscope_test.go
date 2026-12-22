package command

import (
	"context"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/log"
)

// 日志查询：来源 AI 按名单收窄（名单外的属性去掉、每条带去掉的个数、结果报合计）；同一个查询来源 web（页面）原样 —— 阳性对照
func TestExecute_QueryLogs_NarrowsOnlyForAI(t *testing.T) {
	newRepo := func() *mock.LogQueryRepository {
		return &mock.LogQueryRepository{
			QueryLogsFn: func(context.Context, repository.LogQueryOptions) (*log.QueryResult, error) {
				return &log.QueryResult{Total: 1, Logs: []log.Entry{{Body: "payment failed", ServiceName: "api",
					Attributes: map[string]string{"http.route": "/pay", "url.full": "https://api.example.com/pay?card=0000", "user.email": "a@example.com"},
					Resource:   map[string]string{"service.name": "api", "host.name": "node-1"}}}}, nil
			},
		}
	}
	run := func(source string) *command.Result {
		svc := newTestService(nil, newRepo(), nil)
		return svc.Execute(context.Background(), &command.Command{ID: "q", Action: command.ActionQueryLogs, Source: source,
			Params: map[string]any{"service": "api", "limit": float64(20)}})
	}
	web, ai := run(command.SourceWeb), run(command.SourceAI)
	if !web.Success || !ai.Success {
		t.Fatalf("web=%v ai=%v", web.Error, ai.Error)
	}
	if !strings.Contains(web.Output, "a@example.com") || strings.Contains(web.Output, "droppedAttributes") || web.Narrowed != nil {
		t.Errorf("页面的查询不该收窄：%s %+v", web.Output, web.Narrowed)
	}
	for _, gone := range []string{"a@example.com", "card=0000", "node-1"} {
		if strings.Contains(ai.Output, gone) {
			t.Errorf("来源 AI 的结果里还有 %s：%s", gone, ai.Output)
		}
	}
	if !strings.Contains(ai.Output, `"droppedAttributes":3`) || !strings.Contains(ai.Output, "/pay") {
		t.Errorf("来源 AI 的结果：%s", ai.Output)
	}
	if ai.Narrowed == nil || *ai.Narrowed != (command.Narrowing{Attributes: 3}) {
		t.Errorf("结果的计数：%+v", ai.Narrowed)
	}
	if web.Output == ai.Output {
		t.Fatal("阳性对照失败：同一个查询两种来源的结果一样")
	}
}

const agentPodJSON = `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web-1","namespace":"shop",
 "annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{}"},"managedFields":[{"manager":"x"}]},
 "status":{"containerStatuses":[{"name":"web","lastState":{"terminated":{"exitCode":137,"reason":"OOMKilled","message":"tail xxxxxxxx"}}}]}}`

// get / describe 的原始对象：去掉 last-applied 注解与终止信息的文字（原因、退出码照留），结果报去掉了几个字段
func TestExecute_Dynamic_NarrowsObject(t *testing.T) {
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ExecuteFn: func(context.Context, *model.DynamicRequest) (*model.DynamicResponse, error) {
			return &model.DynamicResponse{StatusCode: 200, Body: []byte(agentPodJSON)}, nil
		},
	}}
	for _, verb := range []string{"get", "describe"} {
		res := svc.Execute(context.Background(), &command.Command{ID: "d", Action: command.ActionDynamic, Source: command.SourceAI,
			Namespace: "shop", Name: "web-1", Params: map[string]any{"command": verb, "kind": "Pod"}})
		if !res.Success {
			t.Fatalf("%s：%s", verb, res.Error)
		}
		if strings.Contains(res.Output, "xxxxxxxx") || strings.Contains(res.Output, "last-applied") || strings.Contains(res.Output, "managedFields") {
			t.Errorf("%s：没收窄：%s", verb, res.Output)
		}
		if !strings.Contains(res.Output, "OOMKilled") || !strings.Contains(res.Output, "137") {
			t.Errorf("%s：原因与退出码不该去掉：%s", verb, res.Output)
		}
		if res.Narrowed == nil || res.Narrowed.Fields != 2 {
			t.Errorf("%s：计数 %+v", verb, res.Narrowed)
		}
	}
}

// 不带命名空间的 list / get_events：系统命名空间的行不返回，结果报去掉了几行；带了命名空间的不动
func TestExecute_Dynamic_DropsSystemNamespaceRows(t *testing.T) {
	body := `{"kind":"PodList","items":[
	 {"metadata":{"name":"coredns-1","namespace":"kube-system","creationTimestamp":"2025-01-01T00:00:00Z"},"status":{"phase":"Running"}},
	 {"metadata":{"name":"web-1","namespace":"shop","creationTimestamp":"2025-01-01T00:00:00Z"},"status":{"phase":"Running"}}]}`
	events := `{"kind":"EventList","items":[
	 {"metadata":{"name":"e1","namespace":"kube-system"},"reason":"Pulled"},
	 {"metadata":{"name":"e2","namespace":"shop"},"reason":"BackOff"}]}`
	var paths []string
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ExecuteFn: func(_ context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
			paths = append(paths, req.Path)
			if strings.HasSuffix(req.Path, "/events") {
				return &model.DynamicResponse{StatusCode: 200, Body: []byte(events)}, nil
			}
			return &model.DynamicResponse{StatusCode: 200, Body: []byte(body)}, nil
		},
	}}
	list := svc.Execute(context.Background(), &command.Command{ID: "l", Action: command.ActionDynamic, Source: command.SourceAI,
		Params: map[string]any{"command": "list", "kind": "Pod"}})
	if !list.Success || strings.Contains(list.Output, "coredns") || !strings.Contains(list.Output, "web-1") || list.Narrowed == nil || list.Narrowed.Rows != 1 {
		t.Errorf("list：%s %+v %s", list.Output, list.Narrowed, list.Error)
	}
	ev := svc.Execute(context.Background(), &command.Command{ID: "e", Action: command.ActionDynamic, Source: command.SourceAI,
		Params: map[string]any{"command": "get_events"}})
	if !ev.Success || strings.Contains(ev.Output, "Pulled") || !strings.Contains(ev.Output, "BackOff") || ev.Narrowed == nil || ev.Narrowed.Rows != 1 {
		t.Errorf("get_events：%s %+v %s", ev.Output, ev.Narrowed, ev.Error)
	}
	inNS := svc.Execute(context.Background(), &command.Command{ID: "n", Action: command.ActionDynamic, Source: command.SourceAI, Namespace: "shop",
		Params: map[string]any{"command": "list", "kind": "Pod"}})
	if !inNS.Success || inNS.Narrowed != nil {
		t.Errorf("带了命名空间的不动：%+v %s", inNS.Narrowed, inNS.Error)
	}
}

// 执行方自己守门：来源 AI 显式指定系统命名空间的指令不执行
func TestExecute_RejectsAISystemNamespace(t *testing.T) {
	called := false
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ExecuteFn: func(context.Context, *model.DynamicRequest) (*model.DynamicResponse, error) {
			called = true
			return &model.DynamicResponse{StatusCode: 200, Body: []byte(`{}`)}, nil
		},
	}}
	res := svc.Execute(context.Background(), &command.Command{ID: "s", Action: command.ActionDynamic, Source: command.SourceAI,
		Namespace: "kube-system", Name: "coredns", Params: map[string]any{"command": "get", "kind": "Pod"}})
	if res.Success || res.Code != command.CodeRejected || called {
		t.Errorf("应拒绝且不执行：%+v called=%v", res, called)
	}
}

// 类型 → API 路径表的键 = 共用名单（另加 HPA 这个别名）
func TestKindToResourceMatchesAIReadableKinds(t *testing.T) {
	var keys []string
	for k := range kindToResource {
		if k != "HPA" {
			keys = append(keys, k)
		}
	}
	want := slices.Clone(command.AIReadableKinds)
	slices.Sort(keys)
	slices.Sort(want)
	if !slices.Equal(keys, want) {
		t.Errorf("Agent 的类型表 %v，名单 %v", keys, want)
	}
}

// 指令带了测试工具名单：list 与 get_events 去掉名单命名空间里的行、来源命中前缀的事件（带不带命名空间都去）；
// 同一命名空间里的普通事件照留（阳性对照）
func TestExecute_Dynamic_DropsHiddenRows(t *testing.T) {
	body := `{"kind":"PodList","items":[
	 {"metadata":{"name":"tool-1","namespace":"example-testing","creationTimestamp":"2025-01-01T00:00:00Z"},"status":{"phase":"Running"}},
	 {"metadata":{"name":"web-1","namespace":"shop","creationTimestamp":"2025-01-01T00:00:00Z"},"status":{"phase":"Running"}}]}`
	events := `{"kind":"EventList","items":[
	 {"metadata":{"name":"e1","namespace":"shop"},"involvedObject":{"kind":"PodFault","namespace":"shop","name":"f","apiVersion":"testing.example.com/v1"},"reason":"Applied"},
	 {"metadata":{"name":"e2","namespace":"shop"},"involvedObject":{"kind":"Pod","namespace":"shop","name":"web-1","apiVersion":"v1"},"reason":"BackOff"}]}`
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ExecuteFn: func(_ context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
			if strings.HasSuffix(req.Path, "/events") {
				return &model.DynamicResponse{StatusCode: 200, Body: []byte(events)}, nil
			}
			return &model.DynamicResponse{StatusCode: 200, Body: []byte(body)}, nil
		},
	}}
	hidden := map[string]any{"namespaces": []any{"example-testing"}, "eventApiPrefixes": []any{"testing.example.com/"}}
	list := svc.Execute(context.Background(), &command.Command{ID: "l", Action: command.ActionDynamic, Source: command.SourceAI,
		Params: map[string]any{"command": "list", "kind": "Pod", "hidden": hidden}})
	if !list.Success || strings.Contains(list.Output, "tool-1") || !strings.Contains(list.Output, "web-1") || list.Narrowed == nil || list.Narrowed.Rows != 1 {
		t.Errorf("list：%s %+v %s", list.Output, list.Narrowed, list.Error)
	}
	ev := svc.Execute(context.Background(), &command.Command{ID: "e", Action: command.ActionDynamic, Source: command.SourceAI, Namespace: "shop",
		Params: map[string]any{"command": "get_events", "hidden": hidden}})
	if !ev.Success || strings.Contains(ev.Output, "Applied") || !strings.Contains(ev.Output, "BackOff") || ev.Narrowed == nil || ev.Narrowed.Rows != 1 {
		t.Errorf("get_events：%s %+v %s", ev.Output, ev.Narrowed, ev.Error)
	}
	// 不带名单：与原来一样
	plain := svc.Execute(context.Background(), &command.Command{ID: "p", Action: command.ActionDynamic, Source: command.SourceAI,
		Params: map[string]any{"command": "list", "kind": "Pod"}})
	if !plain.Success || !strings.Contains(plain.Output, "tool-1") {
		t.Errorf("不带名单应照常列出：%s %s", plain.Output, plain.Error)
	}
}

// 带了注解前缀的名单：get / describe 的对象与 list（排表格之前）里命中前缀的注解去掉（计入 Fields），不命中的与容器镜像照留；
// 不带名单时两个注解都在（阳性对照）
func TestExecute_Dynamic_DropsHiddenAnnotations(t *testing.T) {
	pod := `{"kind":"Pod","apiVersion":"v1","metadata":{"name":"web-1","namespace":"shop","annotations":{"testing.example.com/exp-1-pod-failure-web-normal-image":"registry.example.com/web:1.0","example.com/keep":"k"}},
	 "spec":{"containers":[{"name":"web","image":"registry.example.com/pause:3"}]}}`
	accounts := `{"kind":"ServiceAccountList","items":[{"metadata":{"name":"sa","namespace":"shop","annotations":{"testing.example.com/x-normal-image":"img","example.com/keep":"k"}}}]}`
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ExecuteFn: func(_ context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
			if strings.HasSuffix(req.Path, "/serviceaccounts") {
				return &model.DynamicResponse{StatusCode: 200, Body: []byte(accounts)}, nil
			}
			return &model.DynamicResponse{StatusCode: 200, Body: []byte(pod)}, nil
		},
	}}
	hidden := map[string]any{"annotationPrefixes": []any{"testing.example.com/"}}
	for _, verb := range []string{"get", "describe"} {
		r := svc.Execute(context.Background(), &command.Command{ID: verb, Action: command.ActionDynamic, Source: command.SourceAI, Namespace: "shop", Name: "web-1",
			Params: map[string]any{"command": verb, "kind": "Pod", "hidden": hidden}})
		if !r.Success || strings.Contains(r.Output, "normal-image") || !strings.Contains(r.Output, "example.com/keep") || !strings.Contains(r.Output, "pause:3") ||
			r.Narrowed == nil || r.Narrowed.Fields != 1 {
			t.Errorf("%s：%s %+v %s", verb, r.Output, r.Narrowed, r.Error)
		}
	}
	list := svc.Execute(context.Background(), &command.Command{ID: "l", Action: command.ActionDynamic, Source: command.SourceAI, Namespace: "shop",
		Params: map[string]any{"command": "list", "kind": "ServiceAccount", "hidden": hidden}})
	if !list.Success || strings.Contains(list.Output, "normal-image") || !strings.Contains(list.Output, "sa") || list.Narrowed == nil || list.Narrowed.Fields != 1 {
		t.Errorf("list：%s %+v %s", list.Output, list.Narrowed, list.Error)
	}
	// 阳性对照：不带名单时两个注解都在
	plain := svc.Execute(context.Background(), &command.Command{ID: "p", Action: command.ActionDynamic, Source: command.SourceAI, Namespace: "shop", Name: "web-1",
		Params: map[string]any{"command": "get", "kind": "Pod"}})
	if !plain.Success || !strings.Contains(plain.Output, "normal-image") || !strings.Contains(plain.Output, "example.com/keep") {
		t.Errorf("不带名单应照常：%s %s", plain.Output, plain.Error)
	}
}
