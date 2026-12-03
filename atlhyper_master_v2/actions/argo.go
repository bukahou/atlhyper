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
	out := &model.PlanArgo{App: app.Name, PolicyKnown: known, GitEdits: gitEdits(c)}
	if app.Namespace != "" {
		out.App = app.Namespace + "/" + app.Name
	}
	if known {
		out.AutoSync, out.SelfHeal, out.RepoURL, out.Path = app.AutoSync, app.SelfHeal, app.RepoURL, app.Path
		edits := len(out.GitEdits) > 0
		out.Blocked = edits && app.SelfHeal
		out.Reverted = edits && !app.SelfHeal
	}
	return out
}

// gitEdits 这个改动对应 git 里要改的字段（重启不改清单，为空）
func gitEdits(c model.PlanChange) []model.PlanGitEdit {
	container := fmt.Sprintf("spec.template.spec.containers[name=%s]", c.Container)
	switch c.Kind {
	case model.ChangeScale:
		if c.Replicas != nil {
			return []model.PlanGitEdit{{Field: "spec.replicas", Value: strconv.Itoa(int(*c.Replicas))}}
		}
	case model.ChangeUpdateImage, model.ChangeRollbackImage:
		return []model.PlanGitEdit{{Field: container + ".image", Value: c.Image}}
	case model.ChangeSetResources:
		var out []model.PlanGitEdit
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
				out = append(out, model.PlanGitEdit{Field: container + ".resources." + part.name + "." + k, Value: part.values[k]})
			}
		}
		return out
	}
	return []model.PlanGitEdit{}
}
