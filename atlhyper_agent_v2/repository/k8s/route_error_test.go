package k8s

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"

	"k8s.io/client-go/rest"
)

type noRestClient struct{ sdk.K8sClient }

func (noRestClient) RestConfig() *rest.Config { return nil } // 没有 Gateway API：HTTPRoute 一类为空、不算出错

type failingIngresses struct{}

func (failingIngresses) List(context.Context, string, model.ListOptions) ([]cluster.Ingress, error) {
	return nil, errors.New("apiserver timeout")
}
func (failingIngresses) Get(context.Context, string, string) (*cluster.Ingress, error) {
	return nil, nil
}

// 一类路由读失败：交出错误（调用方沿用上一次），不交一份少了一批域名的路由
func TestRouteRepository_ReadFailureIsAnError(t *testing.T) {
	r := NewRouteRepository(noRestClient{}, failingIngresses{}, nil)
	if _, err := r.GetHostBackends(context.Background()); err == nil {
		t.Error("Ingress 读失败时 GetHostBackends 应返回错误")
	}
	if _, err := r.GetServiceHostMap(context.Background()); err == nil {
		t.Error("Ingress 读失败时 GetServiceHostMap 应返回错误")
	}
	if _, err := r.BackendNames(context.Background()); err == nil {
		t.Error("Ingress 读失败时 BackendNames 应返回错误")
	}
}
