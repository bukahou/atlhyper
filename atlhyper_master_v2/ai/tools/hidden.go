package tools

import (
	"context"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/testtools"
)

// 结果在交出前改写成给人读的文字（事件主体、变更行）的工具，在读到数据时就按名单去掉
// （结构化的结果另由底座按同一份名单再过一遍，toolkit.HideTestTools）。

// hiddenOf 这一次要藏的测试工具名单（通道不藏时为空）
func hiddenOf(ctx context.Context) testtools.List {
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		return inv.Hidden
	}
	return testtools.List{}
}

// incidentHidden 事件的主体在名单命名空间里
func incidentHidden(l testtools.List, inc *aiops.Incident) bool {
	if l.HasNamespace(inc.SubjectNamespace) {
		return true
	}
	ns, _, _ := aiops.SplitEntityKey(inc.Subject)
	return l.HasNamespace(ns)
}

// visibleIncidents 去掉主体在名单命名空间里的事件；返回留下的与去掉了几起
func visibleIncidents(l testtools.List, list []*aiops.Incident) ([]*aiops.Incident, int) {
	if l.IsEmpty() {
		return list, 0
	}
	kept := make([]*aiops.Incident, 0, len(list))
	for _, inc := range list {
		if !incidentHidden(l, inc) {
			kept = append(kept, inc)
		}
	}
	return kept, len(list) - len(kept)
}

// visibleChanges 去掉对象在名单命名空间里的变更（返回副本，⛔ 不改读到的那一份）
func visibleChanges(l testtools.List, resp *model.ChangeListResponse) *model.ChangeListResponse {
	if resp == nil || l.IsEmpty() {
		return resp
	}
	out := *resp
	out.Items = make([]model.ChangeItem, 0, len(resp.Items))
	for _, it := range resp.Items {
		if l.HasNamespace(it.Entity.Namespace) {
			out.Total--
			continue
		}
		out.Items = append(out.Items, it)
	}
	return &out
}

// visibleChangesReader 读变更时按名单去掉（装饰器：listChanges 的几次查询都经它）
type visibleChangesReader struct {
	inner  ChangesReader
	hidden testtools.List
}

// ListChanges 见 ChangesReader
func (r visibleChangesReader) ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	out, err := r.inner.ListChanges(ctx, q)
	if err != nil {
		return nil, err
	}
	return visibleChanges(r.hidden, out), nil
}
