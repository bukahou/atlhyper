package actions

import (
	"fmt"
	"sort"
	"strconv"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// argoOf 方案改的对象归不归 Argo CD 管、按同步策略怎么处理（12-03 裁决 ①B）：
// 开了自动纠偏的，会改清单的改动拦下、只给 git 里该改的字段；没开的照常执行并提示下次同步会改回；
// 重启只改 Pod 模板上的注解（不在 git 里），照常。不归 Argo 管或对象不在快照里时为 nil
func argoOf(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanArgo {
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return nil
	}
	app, known := snap.ArgoOwner(w.annotations, w.labels)
	if app == nil {
		return nil
	}
	out := &model.PlanArgo{App: app.Name, PolicyKnown: known, GitEdits: []model.PlanGitEdit{}}
	if app.Namespace != "" {
		out.App = app.Namespace + "/" + app.Name
	}
	edits := gitEdits(c, w)
	if !known {
		for _, e := range edits {
			out.GitEdits = append(out.GitEdits, e.PlanGitEdit)
		}
		return out
	}
	out.AutoSync, out.SelfHeal, out.RepoURL, out.Path = app.AutoSync, app.SelfHeal, app.RepoURL, app.Path
	for _, e := range edits {
		ignored := app.Ignores("apps", w.kind, w.namespace, w.name, e.pointer)
		switch {
		case ignored && app.RespectIgnoreDifferences:
			continue // 同步时也不改写：改了留得住，不用去 git 改
		case !ignored && app.SelfHeal:
			out.Blocked = true // 自动纠偏会马上拉回
		}
		out.GitEdits = append(out.GitEdits, e.PlanGitEdit)
	}
	out.Reverted = !out.Blocked && len(out.GitEdits) > 0
	return out
}

// gitEdit git 里要改的一个字段，带它在对象里的 JSON Pointer（与 Argo 的忽略规则比对用）
type gitEdit struct {
	model.PlanGitEdit
	pointer string
}

// gitEdits 这个改动对应 git 里要改的字段（重启不改清单，为空）
func gitEdits(c model.PlanChange, w *workload) []gitEdit {
	idx := -1
	for i, ct := range w.template.Containers {
		if ct.Name == c.Container {
			idx = i
		}
	}
	field := fmt.Sprintf("spec.template.spec.containers[name=%s]", c.Container)
	pointer := fmt.Sprintf("/spec/template/spec/containers/%d", idx)
	switch c.Kind {
	case model.ChangeScale:
		if c.Replicas != nil {
			return []gitEdit{{model.PlanGitEdit{Field: "spec.replicas", Value: strconv.Itoa(int(*c.Replicas))}, "/spec/replicas"}}
		}
	case model.ChangeUpdateImage, model.ChangeRollbackImage:
		return []gitEdit{{model.PlanGitEdit{Field: field + ".image", Value: c.Image}, pointer + "/image"}}
	case model.ChangeSetResources:
		var out []gitEdit
		for _, part := range []struct {
			name   string
			values map[string]string
		}{{"requests", c.Requests}, {"limits", c.Limits}} {
			keys := make([]string, 0, len(part.values))
			for k := range part.values {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				out = append(out, gitEdit{model.PlanGitEdit{Field: field + ".resources." + part.name + "." + k, Value: part.values[k]},
					pointer + "/resources/" + part.name + "/" + k})
			}
		}
		return out
	}
	return nil
}
