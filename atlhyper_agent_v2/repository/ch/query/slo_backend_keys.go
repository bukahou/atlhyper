package query

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

// backendKeys 指标里的后端 → 服务键。一次查询用一个；要对名字的时候才去读集群里的服务与路由
type backendKeys struct {
	ctx    context.Context
	source repository.BackendNameSource
	names  repository.BackendNames
}

func (r *sloRepository) backendKeys(ctx context.Context) *backendKeys {
	return &backendKeys{ctx: ctx, source: r.backends}
}

// of 带着命名空间的直接拼；没有带的对回服务，对不上的把原样的名字当键 —— 键里没有命名空间就是「认不出后端」（见 slo.KnownBackend）。
// 读不到集群里的服务与路由时返回错误：这一次交出去的话，同一个后端会换一个名字，历史断成两截
func (k *backendKeys) of(namespace, service string) (string, error) {
	if namespace != "" || service == "" || k.source == nil {
		return slo.ServiceKey(namespace, service), nil
	}
	if k.names == nil {
		names, err := k.source.BackendNames(k.ctx)
		if err != nil {
			return "", fmt.Errorf("对不出入口后端是哪个服务: %w", err)
		}
		k.names = names
	}
	if key, ok := k.names.ServiceOf(service); ok {
		return key, nil
	}
	return service, nil
}
