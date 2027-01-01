package services

import (
	"context"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
)

// TraceLookup 这个集群的 K8s Service 在链路里的名字（serviceresolve.Resolver.TracedService）；没有快照时一律当作没有链路数据
func (q *ServicesQuery) TraceLookup(clusterID string) func(namespace, name string) (string, bool) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return func(string, string) (string, bool) { return "", false }
	}
	return serviceresolve.Of(snap).TracedService
}

// ServicePageRef 服务页认的名字（namespace/name）：K8s Service 与链路里的服务按对应规则是同一个时给链路服务的命名空间与名字
// （serviceresolve.Resolver.TracedIdentityOf，按 K8s 落点反查），没有快照或对不上时原样
func (q *ServicesQuery) ServicePageRef(_ context.Context, clusterID, ref string) string {
	ns, name, ok := strings.Cut(ref, "/")
	if !ok {
		return ref
	}
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return ref
	}
	if id, ok := serviceresolve.Of(snap).TracedIdentityOf(ns, name); ok {
		return id.Namespace + "/" + id.Name // 链路服务的命名空间可以与 K8s Service 的不同（按 K8s 落点反查）
	}
	return ref
}

// serviceK8sRef 对应规则认到的 K8s 对象；认不出（第 4 步）时为 nil
func serviceK8sRef(t serviceresolve.ServiceTarget) *model.ServiceK8sRef {
	if t.Basis == "" {
		return nil
	}
	return &model.ServiceK8sRef{Namespace: t.K8sNamespace, Kind: t.Kind, Workload: t.Workload, Basis: t.Basis}
}
