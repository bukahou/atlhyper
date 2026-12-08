// list_changes 按对象查时该查哪些对象：Pod 按属主链（ReplicaSet → Deployment、StatefulSet、DaemonSet、Job → CronJob）一起查；
// 模型按 Deployment 查一个其实是 Pod 的名字时改按那个 Pod 的属主查；属主是 AtlHyper 不记录变更的对象（自定义资源等）时如实说，
// 并列出同命名空间这段时间的其他变更 —— 「没查到」与「AtlHyper 不记录 / 查不了」是两种结果，⛔ 写成同一句「没有变更」
package tools

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/model_v3/cluster"
)

// changeScope 一次按对象查变更要查什么、怎么说
type changeScope struct {
	keys    []string // 要查的变更对象键；为空 = 这个对象的变更 AtlHyper 不记录
	subject string   // 写给模型的对象（「Pod shop/cache-0（由 StatefulSet shop/cache 管理）」）
	checked string   // 查了哪些对象（不止一个时写出来）
	notes   []string // 写在最前面的说明
	// unrecorded 对象（或管它的那一环）的变更 AtlHyper 不记录：另列同命名空间这段时间的其他变更，没查到不说「没有变更」
	unrecorded bool
	namespace  string
	missing    bool // 集群里现在没有这个对象
}

// workloadKinds 实体键里的工作负载类型 → K8s Kind（快照里能核对有没有这个对象的几类）
var workloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet", "job": "Job", "cronjob": "CronJob"}

// resolveChangeScope 按快照认出要查的对象；snap 为 nil（读不到快照）时只查给的对象本身
func resolveChangeScope(snap *cluster.ClusterSnapshot, entity string) changeScope {
	ns, typ, name := aiops.SplitEntityKey(entity)
	plain := changeScope{keys: []string{entity}, subject: aiops.DescribeEntity(entity), namespace: ns}
	switch {
	case typ == "":
		return plain
	case snap == nil:
		if typ == "pod" {
			plain.notes = append(plain.notes, "没读到集群快照，认不出这个 Pod 的属主：只查了 Pod 本身（AtlHyper 下发的操作），它所属工作负载的发布、扩缩容没查")
		}
		return plain
	case typ == "pod":
		return podChangeScope(snap, ns, name)
	case workloadKinds[typ] != "":
		if has, _ := snap.HasObject(ns, workloadKinds[typ], name); has {
			return plain
		}
		if pod, ok := snap.HasObject(ns, "Pod", name); ok && pod {
			s := podChangeScope(snap, ns, name)
			s.notes = append([]string{fmt.Sprintf("集群里没有 %s：这个名字是一个 Pod，下面按它的属主查", plain.subject)}, s.notes...)
			return s
		}
		plain.missing = true
		return plain
	case !aiops.IsKnownEntityType(typ):
		return changeScope{subject: plain.subject, namespace: ns, unrecorded: true,
			notes: []string{fmt.Sprintf("%s：AtlHyper 不记录这种对象的变更（自定义资源），它改没改过从这里看不出", plain.subject)}}
	}
	return plain
}

// podChangeScope Pod 按属主链查：Pod 自己 + 链上 AtlHyper 记变更的；链顶是不记录的对象时写明
func podChangeScope(snap *cluster.ClusterSnapshot, ns, name string) changeScope {
	podKey := aiops.EntityKey(ns, "pod", name)
	scope, ok := changes.PodScopeOf(snap, ns, name)
	if !ok {
		return changeScope{keys: []string{podKey}, subject: aiops.DescribeEntity(podKey), namespace: ns, missing: true}
	}
	s := changeScope{keys: scope.Keys, subject: aiops.DescribeEntity(podKey), namespace: ns}
	if top := scope.Top(); top != nil {
		s.subject += "（由 " + ownerText(ns, *top) + " 管理" + viaText(scope.Owners) + "）"
	}
	if len(scope.Keys) > 1 {
		parts := []string{"Pod 本身"}
		for _, k := range scope.Keys[1:] {
			parts = append(parts, aiops.DescribeEntity(k))
		}
		s.checked = strings.Join(parts, "、")
	}
	if u := scope.Unrecorded; u != nil {
		s.unrecorded = true
		what := "自定义资源"
		if !scope.Custom() {
			what = "没有上一级工作负载"
		}
		s.notes = append(s.notes, fmt.Sprintf("这个 Pod 由 %s（%s）管理，AtlHyper 不记录这种对象的变更，它改没改过从这里看不出；"+
			"下面先列 Pod 本身的（AtlHyper 下发的操作），再列同命名空间这段时间的其他变更", ownerText(ns, *u), what))
	}
	return s
}

// ownerText 「Kind 命名空间/名字」（Kind 原样：自定义资源没有中文叫法）
func ownerText(ns string, o cluster.OwnerRef) string { return o.Kind + " " + ns + "/" + o.Name }

// viaText 属主链有两环时写经过的那一环（「，经 ReplicaSet web-7c9」）
func viaText(owners []cluster.OwnerRef) string {
	if len(owners) < 2 {
		return ""
	}
	return "，经 " + owners[0].Kind + " " + owners[0].Name
}
