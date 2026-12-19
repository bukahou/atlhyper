package conformance

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// CodeLookup 一个服务（命名空间，服务名，环境）的代码来源；不知道时为 nil（整个为 nil = 没接代码来源）
type CodeLookup func(namespace, name, env string) *model.ServiceCodeSource

func (c CodeLookup) of(s *apm.ServiceConformance) *model.ServiceCodeSource {
	if c == nil {
		return nil
	}
	return c(s.Namespace, s.Name, s.Environment)
}

// CodeSourceLister 一个集群的服务的代码来源（codelocate.Locator 满足）
type CodeSourceLister interface {
	Sources(ctx context.Context, clusterID string) (*model.CodeSourceList, error)
}

// LookupFrom 这个集群的代码来源按服务查；没接或读不到时为 nil（代码来源一项只按资源属性判）
func LookupFrom(ctx context.Context, src CodeSourceLister, clusterID string) CodeLookup {
	if src == nil {
		return nil
	}
	list, err := src.Sources(ctx, clusterID)
	if err != nil || list == nil {
		return nil
	}
	by := make(map[[3]string]*model.ServiceCodeSource, len(list.Data))
	for i := range list.Data {
		r := &list.Data[i]
		by[[3]string{r.Namespace, r.Service, r.Environment}] = r
	}
	return func(namespace, name, env string) *model.ServiceCodeSource { return by[[3]string{namespace, name, env}] }
}
