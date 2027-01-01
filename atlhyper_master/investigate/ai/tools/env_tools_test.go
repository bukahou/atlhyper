package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// envErrors 记下列表的条件
type envErrors struct{ got errorgroups.ListQuery }

func (e *envErrors) List(_ context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error) {
	e.got = q
	return &model.ErrorGroupList{Items: []model.ErrorGroupItem{}}, nil
}

func (e *envErrors) Detail(context.Context, errorgroups.DetailQuery) (*model.ErrorGroupDetail, error) {
	return nil, model.ErrErrorGroupNotFound
}

// envPage 记下服务详情的环境
type envPage struct{ env *string }

func (p *envPage) GetServiceDetail(_ context.Context, _, ns, name string, _ *model.APMWindow, env *string) (*model.ServiceDetailView, error) {
	p.env = env
	return &model.ServiceDetailView{Service: model.ServiceRow{Name: name, Namespace: ns}}, nil
}

// 按服务查的工具都能按环境筛：给了 environment 时只看那个环境；不给时与以前一样不分环境
func TestTools_Environment(t *testing.T) {
	errs := &envErrors{}
	page := &envPage{}
	runner := &recordingRunner{}
	reg := toolkit.NewRegistry()
	reg.Register(errorsTool(Deps{Errors: errs}))
	reg.Register(serviceTools(Deps{Services: page, Commands: runner, ToolTimeout: time.Second})...)
	reg.Register(observeTools(Deps{Commands: runner, ToolTimeout: time.Second})...)
	ctx := context.Background()

	if _, err := execTool(ctx, reg, "c1", allowAll, "query_errors", `{"action":"list","service":"checkout","environment":"dev"}`); err != nil {
		t.Fatal(err)
	}
	if errs.got.Env == nil || *errs.got.Env != "dev" {
		t.Errorf("query_errors 按环境筛：%+v", errs.got.Env)
	}
	if _, err := execTool(ctx, reg, "c1", allowAll, "query_errors", `{"action":"list","service":"checkout"}`); err != nil || errs.got.Env != nil {
		t.Errorf("query_errors 不给环境：不分（%v）", err)
	}

	if _, err := execTool(ctx, reg, "c1", allowAll, "query_service", `{"namespace":"shop","name":"checkout","environment":"prod"}`); err != nil {
		t.Fatal(err)
	}
	if page.env == nil || *page.env != "prod" {
		t.Errorf("query_service 按环境：%v", page.env)
	}
	if _, err := execTool(ctx, reg, "c1", allowAll, "query_service", `{"namespace":"shop","name":"checkout"}`); err != nil || page.env != nil {
		t.Errorf("query_service 不给环境：nil（%v）", err)
	}

	runner.reqs = nil
	if _, err := execTool(ctx, reg, "c1", allowAll, "query_traces", `{"service":"checkout","environment":"dev"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := execTool(ctx, reg, "c1", allowAll, "query_logs", `{"service":"checkout","environment":"dev"}`); err != nil {
		t.Fatal(err)
	}
	if len(runner.reqs) != 2 || runner.reqs[0].Params["env"] != "dev" || runner.reqs[1].Params["env"] != "dev" {
		t.Errorf("query_traces / query_logs 下发环境：%+v", runner.reqs)
	}
	runner.reqs = nil
	_, _ = execTool(ctx, reg, "c1", allowAll, "query_traces", `{"service":"checkout"}`)
	if len(runner.reqs) != 1 {
		t.Fatal("没有下发")
	}
	if _, has := runner.reqs[0].Params["env"]; has {
		t.Errorf("不给环境：不下发这一项：%+v", runner.reqs[0].Params)
	}

	// 参数的说明与上限出自结构体（模型看到的与服务端校验的是同一份）
	for _, name := range []string{"query_errors", "query_service", "query_traces", "query_logs"} {
		tool, ok := reg.Lookup(name)
		if !ok {
			t.Fatalf("没有 %s", name)
		}
		b := []byte(tool.InputSchema())
		if !strings.Contains(string(b), `"environment"`) || !strings.Contains(string(b), `"maxLength":128`) {
			t.Errorf("%s 的参数说明里要有 environment 与上限：%s", name, b)
		}
	}
	if _, err := execTool(ctx, reg, "c1", allowAll, "query_errors", `{"action":"list","environment":"`+strings.Repeat("x", 200)+`"}`); err == nil {
		t.Error("超长的 environment 要被拒")
	}
}

// 没给命名空间的服务：实体键按不报命名空间的服务的占位（与引擎同一处拼法）；别的命名空间级对象仍按 default
func TestEntityKeyFor_ServiceWithoutNamespace(t *testing.T) {
	if got, want := entityKeyFor("service", "", "worker"), aiops.ServiceKey("", "worker", ""); got != want {
		t.Errorf("服务：%s，期望 %s", got, want)
	}
	if got := entityKeyFor("pod", "", "worker-0"); got != aiops.EntityKey("default", "pod", "worker-0") {
		t.Errorf("Pod 仍按 default：%s", got)
	}
	if got := entityKeyFor("service", "shop", "checkout"); got != aiops.ServiceKey("shop", "checkout", "") {
		t.Errorf("有命名空间：与以前一样：%s", got)
	}
}

var _ = command.ActionQueryTraces

// 同名服务在几个命名空间都有时：查链路、日志能按命名空间分开，引用的对象也带命名空间；不给时与以前一样不分
func TestTools_Namespace(t *testing.T) {
	runner := &recordingRunner{}
	reg := toolkit.NewRegistry()
	Register(reg, Deps{Commands: runner, ToolTimeout: time.Second})
	for i, name := range []string{"query_traces", "query_logs"} {
		if _, err := execTool(context.Background(), reg, "c1", allowEverything, name, `{"service":"checkout","namespace":"shop"}`); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if got := runner.reqs[2*i].Params["namespace"]; got != "shop" {
			t.Errorf("%s 没把命名空间交给 Agent：%v", name, runner.reqs[2*i].Params)
		}
		if _, err := execTool(context.Background(), reg, "c1", allowEverything, name, `{"service":"checkout"}`); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if _, has := runner.reqs[2*i+1].Params["namespace"]; has {
			t.Errorf("%s 没给命名空间时不该筛：%v", name, runner.reqs[2*i+1].Params)
		}
		tool, _ := reg.Lookup(name)
		r, err := tool.Resolve([]byte(`{"service":"checkout","namespace":"shop"}`))
		if err != nil || len(r.Refs) != 1 || r.Refs[0].Name != "shop/checkout" {
			t.Errorf("%s 引用的对象：%+v %v", name, r, err)
		}
	}
}
