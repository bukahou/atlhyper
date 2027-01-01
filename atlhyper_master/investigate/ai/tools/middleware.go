package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/middleware"
)

// MiddlewareReader 集群里的数据库与缓存（service.Query 满足）
type MiddlewareReader interface {
	ListMiddleware(ctx context.Context, clusterID string) (*model.MiddlewareList, error)
}

const (
	// middlewareCurveWindow 一套的曲线看多久
	middlewareCurveWindow = time.Hour
	// maxMiddlewareNamed 名字对不上时最多列几个有的
	maxMiddlewareNamed = 20
)

type queryMiddlewareParams struct {
	Name string `json:"name,omitempty" jsonschema:"只看这一套：id（如 redis/shop/cache，事件里写的编号就是它）、命名空间/名字，或名字；不填为清单"`
}

// middlewareTool 集群里的数据库与缓存自己的状态
func middlewareTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryMiddlewareParams]{
		Name: "query_middleware",
		Description: "集群里的数据库与缓存（TiDB、Redis……）自己的状态：是不是它本身出了问题、还有谁在用它、是谁把它压满的，用它。" +
			"不填 name 是清单，有事的在前：每一套是什么、health（ok / warn / crit / unknown = 没有它自己的数，⛔ 不当成坏了，也不当成正常）、problems 哪几样不对、各种角色几个、" +
			"usedBy 谁在用（最近 15 分钟，按链路里调用方记的，只列用得最多的几个；null = 没有报这一项，不知道有没有人用；[] = 没有看到谁在用）。" +
			"onlyInTraces：只从链路里看到有人在用、没有它自己的数的一处，why 是为什么。" +
			"填 name 看一套：各实例的内存与磁盘（字节）、连接数、主从落后多少、Redis 的淘汰策略与命中率、TiDB 的语句与报错，用它的服务各自连的哪个库，" +
			"与最近一小时 lastHour：每条曲线现在多少（now；null = 最近几分钟没有数）、最高多少（highest、highestAt），命中率给的是最低（lowest、lowestAt）。" +
			"memory、storage 是字节，commands、queries 每秒几条，evicted 每分钟几个，avgMs 毫秒，hitPct、failedPct 百分比。" +
			"没有给的读数就是不知道，⛔ 不当成 0。evicts 为 true 的 Redis 满了会自己淘汰旧的，内存占满是平常的。" +
			"state：ok / none 一个都没有认出来 / off 自动采集关着 / not_reported 没有报过、不知道有没有。",
		Mentions:    []toolkit.Mention{{Tools: []string{"query_service"}, Text: "一个服务慢在哪、花在每个下游上多久，先用 %s；查到慢在数据库、缓存上，再看这里。"}},
		Permission:  toolkit.PermMetricsRead,
		Sensitivity: toolkit.S0Shape,
		Handler: func(ctx context.Context, clusterID string, p queryMiddlewareParams) (string, error) {
			if d.Middleware == nil {
				return "", errNotWired("数据库与缓存")
			}
			return queryMiddleware(ctx, d, clusterID, p.Name)
		},
	})
}

func queryMiddleware(ctx context.Context, d Deps, clusterID, name string) (string, error) {
	list, err := d.Middleware.ListMiddleware(ctx, clusterID)
	if errors.Is(err, model.ErrSnapshotNotReady) {
		return "", fmt.Errorf("%w：%s", ErrNoClusterData, clusterID)
	}
	if err != nil {
		return "", fmt.Errorf("读数据库与缓存的状态失败: %w", err)
	}
	list = visibleMiddleware(ctx, list)
	// 应用写的地址是链路里的内容，与页面同一条规则
	if !toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermTracesRead, Sensitivity: toolkit.S1Content}) {
		list.HideAddresses()
	}
	if name == "" || len(list.Systems) == 0 { // 一个都没有时说是哪一种没有，⛔ 不说成「没有这一套」
		return marshal(middlewareListOf(list))
	}
	system, err := pickMiddleware(list.Systems, name)
	if err != nil {
		return "", err
	}
	out := middlewareDetailOf(system, list.AddressHidden)
	if len(system.Instances) > 0 { // 只从链路里看到的没有自己的数，不去问
		if err := out.addLastHour(ctx, d, clusterID, system); err != nil {
			return "", err
		}
	}
	return marshal(out)
}

// visibleMiddleware 按测试工具名单去掉；只剩名单里的在用的那几处（只从链路里看到的）也去掉，与集群里没有它们时一样
func visibleMiddleware(ctx context.Context, list *model.MiddlewareList) *model.MiddlewareList {
	out, dropped := toolkit.HideTestToolsIn(list, hiddenOf(ctx))
	if dropped.IsZero() {
		return list
	}
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		inv.RecordNarrowed(dropped)
	}
	out.Systems = slices.DeleteFunc(out.Systems, func(s model.MiddlewareSystem) bool { return s.TracesOnly != nil && len(s.Users) == 0 })
	if out.State == model.MiddlewareListed && len(out.Systems) == 0 {
		out.State = model.MiddlewareNone
	}
	return out
}

// pickMiddleware 按 id 认；不是 id 时按 命名空间/名字 或名字，对上不止一套时要给 id
func pickMiddleware(systems []model.MiddlewareSystem, name string) (*model.MiddlewareSystem, error) {
	var same, all []string
	at := -1
	for i := range systems {
		s := &systems[i]
		if s.ID == name {
			return s, nil
		}
		if all = append(all, s.ID); s.Name != "" && (s.Name == name || s.Namespace+"/"+s.Name == name) {
			at, same = i, append(same, s.ID)
		}
	}
	switch len(same) {
	case 0:
		return nil, fmt.Errorf("%w：没有叫 %s 的数据库或缓存，有的是：%s", toolkit.ErrNotFound, toolkit.ClipValue(name), strings.Join(all[:min(len(all), maxMiddlewareNamed)], "、"))
	case 1:
		return &systems[at], nil
	}
	return nil, fmt.Errorf("%w：叫 %s 的不止一套，name 填 id：%s", toolkit.ErrInvalidParams, name, strings.Join(same[:min(len(same), maxMiddlewareNamed)], "、"))
}

const (
	middlewareCurvesFailed = "最近一小时的曲线这一次没有问到，⛔ 不等于没有变化"
	middlewareCurvesEmpty  = "最近一小时没有收到过它的数"
)

// addLastHour 问最近一小时的曲线，压成几个数。没有问到时照样给别的，写明没有问到；调用被取消、到时限时整个算失败
func (m *middlewareDetailForModel) addLastHour(ctx context.Context, d Deps, clusterID string, system *model.MiddlewareSystem) error {
	if d.Commands == nil {
		m.LastHourNote = middlewareCurvesFailed
		return nil
	}
	raw, err := runCommand(ctx, d, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionQueryMetrics, Source: command.SourceAI, Params: system.HistoryParams(command.TimeWindow{Since: middlewareCurveWindow.String()}).ToParams()})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var curves []middleware.Curve
	if err == nil {
		err = json.Unmarshal([]byte(raw), &curves)
	}
	if err != nil {
		m.LastHourNote = middlewareCurvesFailed
		return nil
	}
	if len(curves) == 0 {
		m.LastHourNote = middlewareCurvesEmpty
		return nil
	}
	fresh := time.Now().Add(-middlewareCurveFresh)
	for _, c := range model.MiddlewareCurvesOf(system.Instances, curves) {
		m.addCurve(&c, fresh)
	}
	return nil
}
