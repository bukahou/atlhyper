package tools

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// hiddenMiddleware withHidden 时多一套名单命名空间里的 Redis、一个名单里的在用的服务、一处只有名单里的在用的
type hiddenMiddleware struct{ withHidden bool }

func (h hiddenMiddleware) ListMiddleware(ctx context.Context, clusterID string) (*model.MiddlewareList, error) {
	list, err := fakeMiddleware{list: shopMiddleware()}.ListMiddleware(ctx, clusterID)
	if err != nil || !h.withHidden {
		return list, err
	}
	tool := model.MiddlewareUser{Namespace: hiddenNS, Service: "tool-a", PerSecond: 99}
	one := list.Systems[0]
	one.ID, one.Namespace, one.Name, one.Users = "redis/"+hiddenNS+"/tool-a", hiddenNS, "tool-a", []model.MiddlewareUser{tool}
	only := list.Systems[3]
	only.ID, only.Users = "traces/mysql/9999", []model.MiddlewareUser{tool}
	list.Systems[0].Users = append([]model.MiddlewareUser{tool}, list.Systems[0].Users...)
	list.Systems, list.Troubled = append([]model.MiddlewareSystem{one, only}, list.Systems...), list.Troubled+1
	return list, nil
}

// 全部都在名单里时，与集群里一个都没有一样
func TestQueryMiddleware_AllHidden(t *testing.T) {
	list := shopMiddleware()
	list.Systems = list.Systems[:1]
	list.Systems[0].Namespace = hiddenNS
	inv := testInvocation()
	inv.Allow, inv.Ceiling, inv.Hidden = allowAll, toolkit.S1Content, coverageHidden
	out, err := queryMiddleware(toolkit.WithInvocation(context.Background(), inv), Deps{Middleware: fakeMiddleware{list: list}}, "c1", "")
	if err != nil || !strings.Contains(out, `"state":"none"`) || !strings.Contains(out, `"troubled":0`) || strings.Contains(out, hiddenNS) {
		t.Errorf("%v %s", err, out)
	}
}
