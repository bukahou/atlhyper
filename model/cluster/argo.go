package cluster

import (
	"strings"
	"time"
)

// ArgoApp 一个 Argo CD 应用的同步策略与来源。方案改的对象归它管时，Master 按它决定照常执行，还是只给出 git 里该改什么
type ArgoApp struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// AutoSync 开了自动同步；SelfHeal 开了自动纠偏（集群里的改动会被改回 git 里的样子）
	AutoSync bool `json:"autoSync"`
	SelfHeal bool `json:"selfHeal"`
	// RepoURL / Path / TargetRevision 清单在哪个仓库的哪个目录（多来源的应用取第一个）
	RepoURL        string `json:"repoUrl,omitempty"`
	Path           string `json:"path,omitempty"`
	TargetRevision string `json:"targetRevision,omitempty"`
	// Ignored 比对时忽略的字段（spec.ignoreDifferences，只取 jsonPointers 写法）：自动纠偏不会因它们触发；
	// RespectIgnoreDifferences 开着时，同步也不改写它们（改了留得住）
	Ignored                  []ArgoIgnore `json:"ignored,omitempty"`
	RespectIgnoreDifferences bool         `json:"respectIgnoreDifferences,omitempty"`
	// Syncs 最近几次同步（status.history 与 status.operationState，按开始时刻从早到晚）：
	// Master 据此认出「对象是在这个应用同步时被改的」。旧版 Agent 不报
	Syncs []ArgoSync `json:"syncs,omitempty"`
}

// ArgoSync 一次同步：起止时刻（Argo 记，秒精度）、同步到的提交、是自动同步还是有人点的
type ArgoSync struct {
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"` // 还在进行时为空
	Revision   string     `json:"revision,omitempty"`
	Automated  bool       `json:"automated,omitempty"`
	// InitiatedBy 手动同步时 Argo 记下的发起人（Argo 的用户名）；自动同步为空
	InitiatedBy string `json:"initiatedBy,omitempty"`
}

// SyncDuring 与 [from, to] 有重叠的同步里最晚开始的那一次（两头各放 slack）；没有时为 nil。
// 还在进行的同步按「到 to 为止」算
func (a *ArgoApp) SyncDuring(from, to time.Time, slack time.Duration) *ArgoSync {
	var found *ArgoSync
	for i := range a.Syncs {
		s := &a.Syncs[i]
		end := to
		if s.FinishedAt != nil {
			end = *s.FinishedAt
		}
		if s.StartedAt.After(to.Add(slack)) || end.Before(from.Add(-slack)) {
			continue
		}
		if found == nil || s.StartedAt.After(found.StartedAt) {
			found = s
		}
	}
	return found
}

// ArgoIgnore 一条忽略规则：哪类对象（名字、命名空间为空 = 不限）的哪些字段
type ArgoIgnore struct {
	Group        string   `json:"group,omitempty"`
	Kind         string   `json:"kind"`
	Namespace    string   `json:"namespace,omitempty"`
	Name         string   `json:"name,omitempty"`
	JSONPointers []string `json:"jsonPointers"`
}

// Ignores 这个对象的这个字段（JSON Pointer）在不在忽略之列：规则的字段等于它或是它的上级都算
func (a *ArgoApp) Ignores(group, kind, namespace, name, pointer string) bool {
	for _, ig := range a.Ignored {
		if ig.Group != group || ig.Kind != kind || (ig.Namespace != "" && ig.Namespace != namespace) || (ig.Name != "" && ig.Name != name) {
			continue
		}
		for _, p := range ig.JSONPointers {
			if p == pointer || strings.HasPrefix(pointer, strings.TrimSuffix(p, "/")+"/") {
				return true
			}
		}
	}
	return false
}

// Argo CD 认对象归哪个应用的两种写法：注解（新版默认）与标签（旧版默认；Helm 也会打这个标签，只有真有同名应用时才算）
const (
	ArgoTrackingAnnotation = "argocd.argoproj.io/tracking-id"
	ArgoInstanceLabel      = "app.kubernetes.io/instance"
)

// ArgoOwner 对象归哪个 Argo 应用管：tracking-id 注解（"<应用>:<组>/<类型>:<命名空间>/<名字>"，应用不在 Argo 自己的命名空间时
// 应用写成 "<命名空间>_<应用>"）优先；没有注解时看实例标签，且要有同名的应用。不归 Argo 管时返回 nil；
// 归 Argo 管、但快照里没有这个应用（Agent 读不到应用），或几个命名空间里有同名的应用、分不清是哪一个时，返回只有名字的 ArgoApp，known = false
func (s *ClusterSnapshot) ArgoOwner(annotations, labels map[string]string) (app *ArgoApp, known bool) {
	if id := annotations[ArgoTrackingAnnotation]; id != "" {
		name, _, _ := strings.Cut(id, ":")
		ns := ""
		if n, a, ok := strings.Cut(name, "_"); ok {
			ns, name = n, a
		}
		if found := s.argoAppsNamed(ns, name); len(found) == 1 {
			return found[0], true
		}
		return &ArgoApp{Namespace: ns, Name: name}, false
	}
	if name := labels[ArgoInstanceLabel]; name != "" {
		switch found := s.argoAppsNamed("", name); len(found) {
		case 0:
		case 1:
			return found[0], true
		default:
			return &ArgoApp{Name: name}, false
		}
	}
	return nil, false
}

// argoAppsNamed 叫这个名字的应用（ns 为空时不限命名空间）
func (s *ClusterSnapshot) argoAppsNamed(ns, name string) []*ArgoApp {
	var out []*ArgoApp
	for i := range s.ArgoApps {
		if a := &s.ArgoApps[i]; a.Name == name && (ns == "" || a.Namespace == ns) {
			out = append(out, a)
		}
	}
	return out
}

// ArgoAppsCollected 这份快照里的 Argo 应用是这一轮采到的（沿用上一次的或采集失败留空的，同步策略可能已经变了）
func (s *ClusterSnapshot) ArgoAppsCollected() bool { return s.collected(StaleKindArgoApps) }
