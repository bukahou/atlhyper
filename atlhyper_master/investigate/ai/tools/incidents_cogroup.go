package tools

import (
	"context"
	"strings"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// coGroupKindText 各种组在工具说明里怎么说（每一种 model.CoGroupKinds 都要有）
var coGroupKindText = map[string]string{
	model.CoGroupKindSimultaneous: "同一条检测在几个对象上几乎同时触发（只是同时发生）",
	model.CoGroupKindReplicas:     "同一组副本先后出了同样的问题",
	model.CoGroupKindNode:         "一台节点出事（不就绪、重启，或 Pod 网络、磁盘、etcd 出了问题）时一起出的几起（代表是节点那一起）",
	model.CoGroupKindRelease:      "同一次发布带出的几起（release 是哪一次发布：同步的应用与提交号）",
	model.CoGroupKindTogether:     "本来互不相干的几处同一分钟一起坏了，源头还不知道（alike 为真是各处同一类毛病，多半是同一个原因；为假是毛病不一样，也可能是碰巧，各处要分开核对；shared 是看得出的共同点，source 为假，不是结论；说不出为 null）",
	model.CoGroupKindEntry:        "从外面进来都要经过的组件坏了、一起打不开的几个入口（代表是那个组件，shared 是它，source 为真）",
	model.CoGroupKindDependency:   "被同一个数据库或集群外面的地址拖慢、拖出错的几起（shared 是那一处，source 为真；它自己没有事件）",
}

// coGroupFieldText 两个查事件的工具里 coGroup 字段的说明（种类按 model.CoGroupKinds 逐一写）
var coGroupFieldText = func() string {
	kinds := make([]string, 0, len(model.CoGroupKinds))
	for _, k := range model.CoGroupKinds {
		kinds = append(kinds, k+" "+coGroupKindText[k])
	}
	return "归成一组的带 coGroup（id 是组编号、即代表那一起的事件号，representative 这一起是不是代表，size 组里几起，kind 组的种类，详情另给 members 各起的事件号）。" +
		"kind 的取值：" + strings.Join(kinds, "；") + "。" +
		"除了写明 shared.source 为真的，组不表示谁引起了谁（因果上的源头看 rootIncidentId）；一组只自动调查代表那一起，调查结论看代表的。"
}()

// peersAllowed 调用人能不能看被调方的主机（与事件接口同一个权限：aiops.PeersPermission）
func peersAllowed(ctx context.Context) bool {
	return toolkit.FieldAllowed(ctx, toolkit.Access{Permission: aiops.PeersPermission, Sensitivity: toolkit.S1Content})
}

// blamedFieldText 事件的 blamed 是什么
const blamedFieldText = "blamed 不为 null 的，这一起多出来的时间或失败大半花在同一个数据库或集群外面的地址上（kind、name，address 只在光看名字分不出是哪一个时才有，外部地址的 name 为空是没有权限看主机名；failing 是出错还是变慢，since 从哪一刻起，sharePct 占多出来的百分之几、说不出为 0，nowMs / usualMs、nowErrorPct / usualErrorPct 现在与平时，" +
	"callers 看得到几个服务在调它、worse 其中几个一起变坏）：源头多半是那一处，它自己没有单独的检测；callers 为 1 时也可能是这个服务自己的查询。"

// coGroupOf 归成的那一组（与事件接口的 coGroup 同一份）：组编号（= 代表的事件号）、这一起是不是代表、组里几起、种类（同一次发布的带是哪一次）；
// 接口给了组里各起时带上它们的事件号
func coGroupOf(g *aiops.IncidentCoGroup) map[string]any {
	out := map[string]any{"id": g.ID, "representative": g.Representative, "size": g.Size, "kind": g.Kind}
	if g.Release != nil {
		out["release"] = g.Release
	}
	if g.Shared != nil {
		out["shared"] = g.Shared
	}
	if g.Kind == model.CoGroupKindTogether {
		out["alike"] = g.Alike
	}
	if len(g.Members) > 0 {
		ids := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			ids = append(ids, m.IncidentID)
		}
		out["members"] = ids
	}
	return out
}

// withGroup 一起事件的 coGroup 与 blamed；没有的不带
func withGroup(row map[string]any, inc *aiops.Incident) {
	if g := inc.CoGroup; g != nil {
		row["coGroup"] = coGroupOf(g)
	}
	if inc.Blamed != nil {
		row["blamed"] = inc.Blamed
	}
}
