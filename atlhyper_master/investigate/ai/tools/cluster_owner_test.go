package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

type notFoundCommands struct{}

func (notFoundCommands) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	return &command.Result{Success: false, Code: command.CodeNotFound, Error: req.TargetKind + " not found"}, nil
}

// 按 Deployment 查一个其实是 Pod 的名字（404）：退回时说清这个名字是 Pod、由谁管，按实际的类型查
func TestQueryCluster_NotFoundHintsActualKind(t *testing.T) {
	tool := queryClusterTool(Deps{Commands: notFoundCommands{}, Snapshots: fakeSnaps{ownerSnapshot()}})
	ctx := toolkit.WithInvocation(context.Background(), testInvocation())
	_, err := tool.Call(ctx, "c1", allowAll, []byte(`{"action":"describe","kind":"Deployment","namespace":"shop","name":"store-0"}`))
	if !errors.Is(err, toolkit.ErrNotFound) {
		t.Fatalf("应为查不到：%v", err)
	}
	for _, want := range []string{"Pod shop/store-0", "StoreCluster shop/store-0", "自定义资源"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("缺 %q：%v", want, err)
		}
	}

	// 属主是 StatefulSet：提示按 StatefulSet 查
	_, err = tool.Call(ctx, "c1", allowAll, []byte(`{"action":"get","kind":"Deployment","namespace":"shop","name":"cache-0"}`))
	if !errors.Is(err, toolkit.ErrNotFound) || !strings.Contains(err.Error(), "StatefulSet shop/cache") {
		t.Errorf("属主是 StatefulSet：%v", err)
	}

	// 名字不是 Pod：照旧只说查不到
	_, err = tool.Call(ctx, "c1", allowAll, []byte(`{"action":"describe","kind":"Deployment","namespace":"shop","name":"gone"}`))
	if !errors.Is(err, toolkit.ErrNotFound) || strings.Contains(err.Error(), "Pod shop/") {
		t.Errorf("不是 Pod 的名字照旧：%v", err)
	}
}

// 说明里让模型按对象实际的类型查（属主看上下文或 describe Pod），⛔ 拿 Pod 名当 Deployment 名
func TestQueryCluster_DescriptionSaysUseActualKind(t *testing.T) {
	d := queryClusterTool(Deps{}).Description()
	for _, want := range []string{"所属", "实际的类型"} {
		if !strings.Contains(d, want) {
			t.Errorf("说明缺 %q：%s", want, d)
		}
	}
}
