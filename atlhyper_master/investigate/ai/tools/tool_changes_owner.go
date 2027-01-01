// list_changes 按对象查时该查哪些对象：Pod 按属主链（ReplicaSet → Deployment、StatefulSet、DaemonSet、Job → CronJob）一起查；
// 模型按 Deployment 查一个其实是 Pod 的名字时改按那个 Pod 的属主查；属主是 AtlHyper 不记录变更的对象（自定义资源等）时如实说，
// 并列出同命名空间这段时间的其他变更 —— 「没查到」与「AtlHyper 不记录 / 查不了」是两种结果，⛔ 写成同一句「没有变更」
package tools

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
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
	// unidentified 按这个名字认不到对象（写在 notes 里）：没查到记录时不说「没有变更」
	unidentified bool
}

// workloadKinds 实体键里的工作负载类型 → K8s Kind（快照里能核对有没有这个对象的几类）
var workloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet", "job": "Job", "cronjob": "CronJob"}

// resolveChangeScope 按快照认出要查的对象；snap 为 nil（读不到快照）时只查给的对象本身。hidden 里的对象不点名
func resolveChangeScope(snap *cluster.ClusterSnapshot, entity string, hidden testtools.List) changeScope {
	ns, typ, name := aiops.SplitEntityKey(entity)
	plain := changeScope{keys: []string{entity}, subject: aiops.DescribeEntity(entity), namespace: ns}
	switch {
	case snap == nil:
		switch typ {
		case "pod":
			plain.notes = append(plain.notes, "没读到集群快照，认不出这个 Pod 的属主：只查了 Pod 本身（AtlHyper 下发的操作），它所属工作负载的发布、扩缩容没查")
		case "", "service":
			plain.unidentified = true
			plain.notes = append(plain.notes, "没读到集群快照，认不出「"+name+"」是哪个工作负载：它改没改过从这里看不出，写成 namespace/deployment/名字 这样的完整写法再查")
		}
		return plain
	case typ == "":
		return bareNameScope(snap, entity, hidden)
	case typ == "pod":
		return podChangeScope(snap, ns, name)
	case typ == "service":
		return serviceNameScope(snap, plain, ns, name, hidden)
	case workloadKinds[typ] != "":
		if has, _ := snap.HasObject(ns, workloadKinds[typ], name); has {
			return plain
		}
		if pod, ok := snap.HasObject(ns, "Pod", name); ok && pod {
			s := podChangeScope(snap, ns, name)
			s.notes = append([]string{fmt.Sprintf("集群里没有 %s：这个名字是一个 Pod，下面按它的属主查", plain.subject)}, s.notes...)
			return s
		}
		return lookupScope(plain, lookupWorkload(snap, ns, name, false, hidden), name)
	case !aiops.IsKnownEntityType(typ):
		return changeScope{subject: plain.subject, namespace: ns, unrecorded: true,
			notes: []string{fmt.Sprintf("%s：AtlHyper 不记录这种对象的变更（自定义资源），它改没改过从这里看不出", plain.subject)}}
	}
	return plain
}

// lookupScope 没有问的那个工作负载时按名字认到了什么：认到了查认到的（写明按什么认的）；认不到写明没有、给最像的几个，
// 仍按原来的键查一次（对象可能已经删掉，删之前的变更还在）
func lookupScope(asked changeScope, l workloadLookup, name string) changeScope {
	switch {
	case len(l.Found) > 0 && l.Meaning == nameOfWorkload:
		return foundScope(asked, l, fmt.Sprintf("集群里没有 %s：叫这个名字的是 %s，下面是它的变更", asked.subject, workloadTexts(l.Found)))
	case len(l.Found) > 1:
		return foundScope(asked, l, fmt.Sprintf("「%s」是%s，不是工作负载的名字：它的几个环境对到 %s，下面是这几个的变更", name, nameMeaningTexts[l.Meaning], workloadTexts(l.Found)))
	case len(l.Found) == 1:
		return foundScope(asked, l, fmt.Sprintf("「%s」是%s，不是工作负载的名字：按服务与工作负载的对应认到 %s，下面是它的变更", name, nameMeaningTexts[l.Meaning], workloadTexts(l.Found)))
	case l.Service:
		asked.keys, asked.unrecorded = nil, true
		asked.notes = append(asked.notes, fmt.Sprintf("「%s」是%s，但对不上集群里的工作负载：它改没改过从这里看不出（发布、扩缩容记在工作负载上）", name, nameMeaningTexts[l.Meaning]))
		return asked
	case len(l.Uncollected) > 0:
		asked.unidentified = true
		asked.notes = append(asked.notes, fmt.Sprintf("这一轮没采到 %s 的列表，认不出有没有 %s", strings.Join(l.Uncollected, "、"), asked.subject))
		return asked
	}
	asked.missing, asked.unidentified = true, true
	asked.notes = append(asked.notes, fmt.Sprintf("集群里现在没有 %s，也没有叫这个的服务或 Pod（名字可能不对，或已经删掉）。%s", asked.subject, l.similarText()))
	return asked
}

// foundScope 查认到的那几个工作负载
func foundScope(asked changeScope, l workloadLookup, note string) changeScope {
	s := changeScope{subject: workloadTexts(l.Found), namespace: l.Found[0].Namespace, notes: []string{note}}
	for _, w := range l.Found {
		s.keys = append(s.keys, w.entityKey())
	}
	return s
}

// serviceNameScope 问的是一个服务：发布、扩缩容记在工作负载上，按对应规则认到工作负载再查；
// 选中的 Pod 不归内置工作负载管时按其中一个 Pod 的属主说
func serviceNameScope(snap *cluster.ClusterSnapshot, asked changeScope, ns, name string, hidden testtools.List) changeScope {
	l := lookupWorkload(snap, ns, name, true, hidden)
	if len(l.Pods) > 0 {
		podNs, pod, _ := strings.Cut(l.Pods[0], "/")
		s := podChangeScope(snap, podNs, pod)
		s.notes = append([]string{fmt.Sprintf("「%s」是%s，它的 Pod 不归同一个 Deployment、StatefulSet 或 DaemonSet 管：下面按其中一个 Pod（%s）查", name, nameMeaningTexts[l.Meaning], l.Pods[0])}, s.notes...)
		return s
	}
	return lookupScope(asked, l, name)
}

// bareNameScope 没按 namespace/type/name 写（只有名字，或 namespace/名字）：按名字认
func bareNameScope(snap *cluster.ClusterSnapshot, entity string, hidden testtools.List) changeScope {
	ns, name, ok := strings.Cut(entity, "/")
	if !ok {
		ns, name = "", entity
	}
	asked := changeScope{keys: []string{entity}, subject: "「" + entity + "」", namespace: ns}
	l := lookupWorkload(snap, ns, name, false, hidden)
	if l.Meaning == nameOfWorkload && len(l.Found) > 0 {
		return foundScope(asked, l, fmt.Sprintf("%s按名字认到 %s", asked.subject, workloadTexts(l.Found)))
	}
	if len(l.Found) == 0 && len(l.Pods) > 0 {
		podNs, _, _ := strings.Cut(l.Pods[0], "/")
		return serviceNameScope(snap, asked, podNs, name, hidden)
	}
	s := lookupScope(asked, l, name)
	if s.unrecorded && s.namespace == "" {
		s.unrecorded, s.unidentified = false, true // 不知道命名空间，列不出同命名空间的其他变更
	}
	return s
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
