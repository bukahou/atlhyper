// Package insight 每页顶上那句结论：按规则生成（不调大模型），后端只给代码和参数。
//
// 每个 scope 一个规则文件；规则的入参就是这一页同样权限能看到的数据，不会把高权限的内容带给低权限的人。
package insight

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// Request 一次求结论
type Request struct {
	Scope     string
	ClusterID string
	Key       string // 有的 scope 针对一个对象（节点名、ns/name……）
	From, To  time.Time
	Window    string // SLO 的统计窗口（slo.domain 用，与页面相同；空 = 默认窗口）
	// errors 用：与错误页同样只看一个服务、一类（server / client）；空 = 不筛
	Service, ErrorClass string
	// errors 用：与 Service 一起，只看这个服务命名空间的（nil = 不分命名空间）
	Namespace *string
	// service 用：与详情同一个环境；errors 用：与错误页同一个环境筛选（nil = 没指定；指向空串 = 未标环境）
	Env *string
	// EnvGroup services / map / errors / traces / slo 用：与页面最上面选的同一组环境（apm.EnvGroupOf）；空 = 全部
	EnvGroup string
	// Loc 看的人的时区：事件页那句的「最近 7 天」按它的日历切（与事件页的汇总同一个 tz）；nil = UTC
	Loc *time.Location
	// 顶栏选了「最近 15 分钟」以外的时间窗时，网关按窗口现查的数据（为 nil = 用快照）
	APM  *model.APMWindow  // traces 用
	Logs *model.LogsWindow // logs 用
}

// Builder 生成结论（Service 满足；网关只认它）
type Builder interface {
	Build(ctx context.Context, req Request) (*model.Insight, error)
}

var (
	// ErrUnknownScope 没有这个 scope 的规则
	ErrUnknownScope = errors.New("没有这个 scope 的结论规则")
	// ErrNotReady 这一页的数据还没有（集群还没上报）
	ErrNotReady = errors.New("数据还没有就绪")
	// ErrNotFound key 指向的对象不存在
	ErrNotFound = errors.New("对象不存在")
	// ErrInvalidParams 参数不对（如不认识的窗口）
	ErrInvalidParams = errors.New("参数不对")
)

// rule 一个 scope 的规则
type rule func(ctx context.Context, req Request) (*model.Insight, error)
