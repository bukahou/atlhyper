package mock

import (
	"AtlHyper/model_v3/command"
	"context"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/model_v3/cluster"
)

// PodRepository mock
type PodRepository struct {
	ListFn    func(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Pod, error)
	GetFn     func(ctx context.Context, namespace, name string) (*cluster.Pod, error)
	GetLogsFn func(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error)
}

func (m *PodRepository) List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Pod, error) {
	if m.ListFn != nil {
		return m.ListFn(ctx, namespace, opts)
	}
	return nil, nil
}
func (m *PodRepository) Get(ctx context.Context, namespace, name string) (*cluster.Pod, error) {
	if m.GetFn != nil {
		return m.GetFn(ctx, namespace, name)
	}
	return nil, nil
}
func (m *PodRepository) GetLogs(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error) {
	if m.GetLogsFn != nil {
		return m.GetLogsFn(ctx, namespace, name, opts)
	}
	return "", nil
}

// GenericRepository mock
type GenericRepository struct {
	// Guards 每次写带来的护栏，按先后
	Guards                 []command.WriteGuard
	DeletePodFn            func(ctx context.Context, namespace, name string, opts model.DeleteOptions) error
	ScaleWorkloadFn        func(ctx context.Context, kind, namespace, name string, replicas int32) error
	RestartWorkloadFn      func(ctx context.Context, kind, namespace, name string) error
	UpdateWorkloadImageFn  func(ctx context.Context, kind, namespace, name, container, image string) error
	SetWorkloadResourcesFn func(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string) error
	// WorkloadIdentityFn 不设时返回空 UID 与 generation 0
	CordonNodeFn       func(ctx context.Context, name string) error
	UncordonNodeFn     func(ctx context.Context, name string) error
	GetConfigMapDataFn func(ctx context.Context, namespace, name string) (map[string]string, error)
	GetSecretContentFn func(ctx context.Context, namespace, name string) (*cluster.Secret, map[string]string, error)
	ListPodSpecsFn     func(ctx context.Context, namespace string) ([]cluster.Pod, error)
	// GetWorkloadPodFn 不设时返回一个没有容器的 Pod（看不出是 AtlHyper 自己的）
	GetWorkloadPodFn func(ctx context.Context, kind, namespace, name string) (*cluster.Pod, error)
	ExecuteFn        func(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error)
}

func (m *GenericRepository) DeletePod(ctx context.Context, namespace, name string, opts model.DeleteOptions, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.DeletePodFn != nil {
		return m.DeletePodFn(ctx, namespace, name, opts)
	}
	return nil
}

func (m *GenericRepository) ScaleWorkload(ctx context.Context, kind, namespace, name string, replicas int32, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.ScaleWorkloadFn != nil {
		return m.ScaleWorkloadFn(ctx, kind, namespace, name, replicas)
	}
	return nil
}

func (m *GenericRepository) RestartWorkload(ctx context.Context, kind, namespace, name string, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.RestartWorkloadFn != nil {
		return m.RestartWorkloadFn(ctx, kind, namespace, name)
	}
	return nil
}

func (m *GenericRepository) UpdateWorkloadImage(ctx context.Context, kind, namespace, name, container, image string, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.UpdateWorkloadImageFn != nil {
		return m.UpdateWorkloadImageFn(ctx, kind, namespace, name, container, image)
	}
	return nil
}

func (m *GenericRepository) CordonNode(ctx context.Context, name string, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.CordonNodeFn != nil {
		return m.CordonNodeFn(ctx, name)
	}
	return nil
}

func (m *GenericRepository) UncordonNode(ctx context.Context, name string, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.UncordonNodeFn != nil {
		return m.UncordonNodeFn(ctx, name)
	}
	return nil
}

func (m *GenericRepository) GetConfigMapData(ctx context.Context, namespace, name string) (map[string]string, error) {
	if m.GetConfigMapDataFn != nil {
		return m.GetConfigMapDataFn(ctx, namespace, name)
	}
	return nil, nil
}

func (m *GenericRepository) GetSecretContent(ctx context.Context, namespace, name string) (*cluster.Secret, map[string]string, error) {
	if m.GetSecretContentFn != nil {
		return m.GetSecretContentFn(ctx, namespace, name)
	}
	return &cluster.Secret{}, nil, nil
}

func (m *GenericRepository) GetWorkloadPod(ctx context.Context, kind, namespace, name string) (*cluster.Pod, error) {
	if m.GetWorkloadPodFn != nil {
		return m.GetWorkloadPodFn(ctx, kind, namespace, name)
	}
	return &cluster.Pod{Summary: cluster.PodSummary{Namespace: namespace, Name: name}}, nil
}

func (m *GenericRepository) ListPodSpecs(ctx context.Context, namespace string) ([]cluster.Pod, error) {
	if m.ListPodSpecsFn != nil {
		return m.ListPodSpecsFn(ctx, namespace)
	}
	return nil, nil
}

func (m *GenericRepository) Execute(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
	if m.ExecuteFn != nil {
		return m.ExecuteFn(ctx, req)
	}
	return nil, nil
}

func (m *GenericRepository) SetWorkloadResources(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string, guard command.WriteGuard) error {
	m.Guards = append(m.Guards, guard)
	if m.SetWorkloadResourcesFn != nil {
		return m.SetWorkloadResourcesFn(ctx, kind, namespace, name, container, requests, limits)
	}
	return nil
}
