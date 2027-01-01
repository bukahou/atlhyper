package service

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// QueryServices 新界面的服务列表
type QueryServices interface {
	// ListServiceRows 服务列表（按影响排序，带曲线、Pod 与状态）；还没有快照时返回 (nil, nil)，没有链路数据时是空列表
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, scope apm.ServiceScope) (*model.ServiceListView, error)
	// TracedServiceNamed 按名字（链路里的服务名或 K8s Service 名）查服务时查的是链路里的哪一个；没给环境而落点认得出时补上环境，对不上时原样
	TracedServiceNamed(ctx context.Context, clusterID, namespace, name string, env *string) (tracedNamespace, tracedName string, tracedEnv *string, err error)
	// GetServiceDetail 一个服务的详情，名字给链路里的服务名或 K8s Service 名都行；还没有链路数据或链路里没有这个服务时返回 (nil, nil)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error)
	// GetServiceMap 依赖图（入口 / 网关与前端 / 业务 / 数据 四层）；还没有快照时返回 (nil, nil)，没有拓扑数据时是空图
	GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
	// GetServiceDirectory 这个集群里见过的服务的身份（应用、短名字、颜色、哪组环境）与环境清单；还没有快照时返回 (nil, nil)
	GetServiceDirectory(ctx context.Context, clusterID string) (*model.ServiceDirectoryView, error)
	// IncidentEnvGroups 每起事件属于哪一组环境（事件编号 → 组）；不分环境的不在里面
	IncidentEnvGroups(ctx context.Context, clusterID string, list []*aiops.Incident) (map[string]string, error)
	// ServicePageRef 服务页认的名字（namespace/name）：K8s Service 与链路里的服务按对应规则是同一个时给链路名，否则原样
	ServicePageRef(ctx context.Context, clusterID, ref string) string
	// ServiceUsualRanges 一个服务每项有基线的指标平时的范围（与服务详情的 ranges 同一份）；没有快照或没有基线时为空数组
	// env 为 nil = 不知道哪个环境（这一轮只有一个环境时就是它）
	ServiceUsualRanges(ctx context.Context, clusterID, namespace, name string, env *string) ([]model.ServiceMetricRange, error)
}
