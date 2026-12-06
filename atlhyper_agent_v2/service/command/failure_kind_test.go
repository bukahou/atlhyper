package command

import (
	"context"
	"fmt"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
)

// 对象不存在：client-go 的 NotFound 与动态查询的 HTTP 404 都归「查不到对象」，按类型判（⛔ 不看文字）
func TestResultCode_NotFound(t *testing.T) {
	nf := apierrors.NewNotFound(schema.GroupResource{Resource: "configmaps"}, "app")
	for name, err := range map[string]error{
		"client-go NotFound": nf,
		"包了一层的 NotFound":     fmt.Errorf("get configmap: %w", nf),
		"动态查询 404":           fmt.Errorf("execute: %w", &apiStatusError{status: 404}),
		"动态查询 404（不论正文写什么）":  &apiStatusError{status: 404, body: "forbidden timeout"},
	} {
		if got := resultCode(err); got != command.CodeNotFound {
			t.Errorf("%s：%s", name, got)
		}
	}
	for status, want := range map[int]string{400: command.CodeInvalidParams, 422: command.CodeInvalidParams, 401: command.CodeForbidden, 403: command.CodeForbidden,
		408: command.CodeTimeout, 504: command.CodeTimeout, 429: command.CodeUnavailable, 503: command.CodeUnavailable, 500: command.CodeFailed} {
		if got := resultCode(&apiStatusError{status: status}); got != want {
			t.Errorf("HTTP %d：%s，应为 %s", status, got, want)
		}
	}
	if !command.IsKnownResultCode(command.CodeNotFound) {
		t.Error("not_found 是已定义的类别")
	}
}

// 动态查询的几种失败带上类型码：对象不存在、参数不合规（缺 kind、类型不在名单里、缺名字）
func TestExecute_Dynamic_FailureCodes(t *testing.T) {
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ExecuteFn: func(context.Context, *model.DynamicRequest) (*model.DynamicResponse, error) {
			return &model.DynamicResponse{StatusCode: 404, Body: []byte(`{"kind":"Status","reason":"NotFound"}`)}, nil
		},
	}}
	cases := map[string]struct {
		cmd  command.Command
		want string
	}{
		"对象不存在":    {command.Command{Namespace: "shop", Name: "gone", Params: map[string]any{"command": "get", "kind": "Pod"}}, command.CodeNotFound},
		"缺 kind":   {command.Command{Params: map[string]any{"command": "list"}}, command.CodeInvalidParams},
		"类型不在名单里":  {command.Command{Params: map[string]any{"command": "list", "kind": "Secret"}}, command.CodeInvalidParams},
		"get 没给名字": {command.Command{Namespace: "shop", Params: map[string]any{"command": "get", "kind": "Pod"}}, command.CodeInvalidParams},
	}
	for name, c := range cases {
		cmd := c.cmd
		cmd.ID, cmd.Action, cmd.Source = "f", command.ActionDynamic, command.SourceAI
		res := svc.Execute(context.Background(), &cmd)
		if res.Success || res.Code != c.want {
			t.Errorf("%s：code=%q success=%v err=%s", name, res.Code, res.Success, res.Error)
		}
	}
	// ConfigMap 读不到（client-go 的 NotFound）
	svc.genericRepo = &mock.GenericRepository{GetConfigMapDataFn: func(context.Context, string, string) (map[string]string, error) {
		return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "configmaps"}, "app")
	}}
	res := svc.Execute(context.Background(), &command.Command{ID: "c", Action: command.ActionGetConfigMap, Source: command.SourceWeb, Namespace: "shop", Name: "app"})
	if res.Code != command.CodeNotFound {
		t.Errorf("ConfigMap 不存在：%q %s", res.Code, res.Error)
	}
}
