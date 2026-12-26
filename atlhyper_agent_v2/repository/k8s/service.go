package k8s

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var serviceLog = logger.Module("Service")

// sliceWarnEvery 读 EndpointSlice 失败时多久提醒一次（没给权限时每轮都会失败）
const sliceWarnEvery = 10 * time.Minute

// serviceRepository Service 仓库实现
type serviceRepository struct {
	client sdk.K8sClient

	mu            sync.Mutex
	lastSliceWarn time.Time
}

// NewServiceRepository 创建 Service 仓库
func NewServiceRepository(client sdk.K8sClient) repository.ServiceRepository {
	return &serviceRepository{client: client}
}

// List 列出 Service
func (r *serviceRepository) List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Service, error) {
	k8sServices, err := r.client.ListServices(ctx, namespace, sdk.ListOptions{
		LabelSelector: opts.LabelSelector,
		FieldSelector: opts.FieldSelector,
		Limit:         opts.Limit,
	})
	if err != nil {
		return nil, err
	}

	services := make([]cluster.Service, 0, len(k8sServices))
	for i := range k8sServices {
		services = append(services, ConvertService(&k8sServices[i]))
	}
	// 后端读不到不影响 Service 本身：Backends 留空，Master 退回按选择器认 Pod；失败照样留痕（限频）
	slices, err := r.client.ListEndpointSlices(ctx, namespace)
	if err != nil {
		r.warnSlices(err)
		return services, nil
	}
	AttachBackends(services, slices)
	return services, nil
}

func (r *serviceRepository) warnSlices(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := time.Now(); now.Sub(r.lastSliceWarn) >= sliceWarnEvery {
		r.lastSliceWarn = now
		serviceLog.Warn("读 EndpointSlice 失败，Service 的后端留空（检查 Station 是否有 discovery.k8s.io endpointslices 的 list 权限）", "err", err)
	}
}

// Get 获取单个 Service
func (r *serviceRepository) Get(ctx context.Context, namespace, name string) (*cluster.Service, error) {
	k8sService, err := r.client.GetService(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	service := ConvertService(k8sService)
	return &service, nil
}
