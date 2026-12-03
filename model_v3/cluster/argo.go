package cluster

import "strings"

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
}

// Argo CD 认对象归哪个应用的两种写法：注解（新版默认）与标签（旧版默认；Helm 也会打这个标签，只有真有同名应用时才算）
const (
	ArgoTrackingAnnotation = "argocd.argoproj.io/tracking-id"
	ArgoInstanceLabel      = "app.kubernetes.io/instance"
)

// ArgoOwner 对象归哪个 Argo 应用管：tracking-id 注解（"<应用>:<组>/<类型>:<命名空间>/<名字>"，应用不在 Argo 自己的命名空间时
// 应用写成 "<命名空间>_<应用>"）优先；没有注解时看实例标签，且要有同名的应用。不归 Argo 管时返回 nil；
// 归 Argo 管、但快照里没有这个应用（Agent 读不到应用）时返回只有名字的 ArgoApp，known = false
func (s *ClusterSnapshot) ArgoOwner(annotations, labels map[string]string) (app *ArgoApp, known bool) {
	if id := annotations[ArgoTrackingAnnotation]; id != "" {
		name, _, _ := strings.Cut(id, ":")
		ns := ""
		if n, a, ok := strings.Cut(name, "_"); ok {
			ns, name = n, a
		}
		if found := s.findArgoApp(ns, name); found != nil {
			return found, true
		}
		return &ArgoApp{Namespace: ns, Name: name}, false
	}
	if name := labels[ArgoInstanceLabel]; name != "" {
		if found := s.findArgoApp("", name); found != nil {
			return found, true
		}
	}
	return nil, false
}

// findArgoApp 按名字找应用（ns 为空时不限命名空间）
func (s *ClusterSnapshot) findArgoApp(ns, name string) *ArgoApp {
	for i := range s.ArgoApps {
		if a := &s.ArgoApps[i]; a.Name == name && (ns == "" || a.Namespace == ns) {
			return a
		}
	}
	return nil
}
