package k8s

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var argoAppGVR = schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}

var argoLog = logger.Module("ArgoApps")

// argoWarnEvery 没有读应用的权限时多久提醒一次（每轮都会被拒绝）
const argoWarnEvery = 10 * time.Minute

type argoAppRepository struct {
	client sdk.K8sClient

	mu       sync.Mutex
	lastWarn time.Time
}

// NewArgoAppRepository 读 Argo CD 应用的同步策略（只读 applications.argoproj.io）
func NewArgoAppRepository(client sdk.K8sClient) repository.ArgoAppRepository {
	return &argoAppRepository{client: client}
}

// List 所有命名空间的 Argo 应用。集群没装 Argo（没有这个 CRD）时返回空；没有读权限时也返回空、隔一阵提醒一次
// （Master 认不出按标签归 Argo 管的对象，带注解的按「读不到策略」处理）；其余错误返回给快照（沿用上一次）
func (r *argoAppRepository) List(ctx context.Context) ([]cluster.ArgoApp, error) {
	cfg := r.client.RestConfig()
	if cfg == nil {
		return []cluster.ArgoApp{}, nil
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create dynamic client: %w", err)
	}
	list, err := dyn.Resource(argoAppGVR).Namespace("").List(ctx, metav1.ListOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
			return []cluster.ArgoApp{}, nil
		}
		if apierrors.IsForbidden(err) {
			r.mu.Lock()
			if now := time.Now(); now.Sub(r.lastWarn) >= argoWarnEvery {
				r.lastWarn = now
				argoLog.Warn("读 Argo 应用被拒绝，方案认不出归 Argo 管的对象（检查 Station 是否有 argoproj.io applications 的 list 权限）", "err", err)
			}
			r.mu.Unlock()
			return []cluster.ArgoApp{}, nil
		}
		return nil, fmt.Errorf("list argo applications: %w", err)
	}
	out := make([]cluster.ArgoApp, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, argoAppOf(&list.Items[i]))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// argoAppOf 从 Application 的 unstructured 形态取同步策略与来源（多来源的取第一个）
func argoAppOf(u *unstructured.Unstructured) cluster.ArgoApp {
	a := cluster.ArgoApp{Namespace: u.GetNamespace(), Name: u.GetName()}
	if automated, found, _ := unstructured.NestedMap(u.Object, "spec", "syncPolicy", "automated"); found && automated != nil {
		a.AutoSync = true
		a.SelfHeal, _, _ = unstructured.NestedBool(automated, "selfHeal")
	}
	if opts, ok, _ := unstructured.NestedStringSlice(u.Object, "spec", "syncPolicy", "syncOptions"); ok {
		a.RespectIgnoreDifferences = slices.Contains(opts, "RespectIgnoreDifferences=true")
	}
	if ignores, ok, _ := unstructured.NestedSlice(u.Object, "spec", "ignoreDifferences"); ok {
		for _, raw := range ignores {
			m, _ := raw.(map[string]any)
			if m == nil {
				continue
			}
			ig := cluster.ArgoIgnore{}
			ig.Group, _, _ = unstructured.NestedString(m, "group")
			ig.Kind, _, _ = unstructured.NestedString(m, "kind")
			ig.Namespace, _, _ = unstructured.NestedString(m, "namespace")
			ig.Name, _, _ = unstructured.NestedString(m, "name")
			ig.JSONPointers, _, _ = unstructured.NestedStringSlice(m, "jsonPointers")
			if ig.Kind != "" && len(ig.JSONPointers) > 0 { // jqPathExpressions / managedFieldsManagers 写法不认，按没忽略算（偏保守）
				a.Ignored = append(a.Ignored, ig)
			}
		}
	}
	source, found, _ := unstructured.NestedMap(u.Object, "spec", "source")
	if !found {
		if sources, ok, _ := unstructured.NestedSlice(u.Object, "spec", "sources"); ok && len(sources) > 0 {
			source, _ = sources[0].(map[string]any)
		}
	}
	if source != nil {
		a.RepoURL, _, _ = unstructured.NestedString(source, "repoURL")
		a.Path, _, _ = unstructured.NestedString(source, "path")
		a.TargetRevision, _, _ = unstructured.NestedString(source, "targetRevision")
	}
	a.Syncs = argoSyncsOf(u)
	return a
}

// maxArgoSyncs 每个应用最多带几次同步（Argo 默认的 revisionHistoryLimit 也是 10）
const maxArgoSyncs = 10

// argoSyncsOf 最近几次同步：status.history（已完成的），加上 status.operationState（正在进行或最近一次的；与历史里同一次时不重复）。
// 按开始时刻从早到晚，最多 maxArgoSyncs 次
func argoSyncsOf(u *unstructured.Unstructured) []cluster.ArgoSync {
	var out []cluster.ArgoSync
	if history, ok, _ := unstructured.NestedSlice(u.Object, "status", "history"); ok {
		for _, raw := range history {
			h, _ := raw.(map[string]any)
			if h == nil {
				continue
			}
			finished, ok := nestedTime(h, "deployedAt")
			if !ok {
				continue
			}
			started, ok := nestedTime(h, "deployStartedAt")
			if !ok {
				started = finished
			}
			sync := cluster.ArgoSync{StartedAt: started, FinishedAt: &finished, Revision: revisionOf(h)}
			sync.Automated, sync.InitiatedBy = initiatedBy(h, "initiatedBy")
			out = append(out, sync)
		}
	}
	if op, ok, _ := unstructured.NestedMap(u.Object, "status", "operationState"); ok && op != nil {
		if started, ok := nestedTime(op, "startedAt"); ok && !hasSyncAt(out, started) {
			sync := cluster.ArgoSync{StartedAt: started}
			if finished, ok := nestedTime(op, "finishedAt"); ok {
				sync.FinishedAt = &finished
			}
			if result, ok, _ := unstructured.NestedMap(op, "syncResult"); ok {
				sync.Revision = revisionOf(result)
			}
			if operation, ok, _ := unstructured.NestedMap(op, "operation"); ok {
				sync.Automated, sync.InitiatedBy = initiatedBy(operation, "initiatedBy")
			}
			out = append(out, sync)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	if len(out) > maxArgoSyncs {
		out = out[len(out)-maxArgoSyncs:]
	}
	return out
}

// nestedTime RFC 3339 的时刻字段
func nestedTime(m map[string]any, field string) (time.Time, bool) {
	s, ok, _ := unstructured.NestedString(m, field)
	if !ok || s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	return t.UTC(), err == nil
}

// revisionOf revision，多来源的应用取 revisions 的第一个
func revisionOf(m map[string]any) string {
	if r, ok, _ := unstructured.NestedString(m, "revision"); ok && r != "" {
		return r
	}
	if rs, ok, _ := unstructured.NestedStringSlice(m, "revisions"); ok && len(rs) > 0 {
		return rs[0]
	}
	return ""
}

// initiatedBy 是不是自动同步、手动同步的发起人
func initiatedBy(m map[string]any, field string) (automated bool, username string) {
	by, ok, _ := unstructured.NestedMap(m, field)
	if !ok || by == nil {
		return false, ""
	}
	automated, _, _ = unstructured.NestedBool(by, "automated")
	if !automated {
		username, _, _ = unstructured.NestedString(by, "username")
	}
	return automated, username
}

func hasSyncAt(syncs []cluster.ArgoSync, started time.Time) bool {
	for _, s := range syncs {
		if s.StartedAt.Equal(started) {
			return true
		}
	}
	return false
}
