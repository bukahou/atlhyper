package actions

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// ArgoFor 改动的对象归不归 Argo CD 管、按同步策略会怎样（方案与资源页的操作弹窗共用这一个判断）：
// 开了自动同步或自动纠偏的，会改清单的改动很快会被改回（方案拦下、只给 git 里该改的字段；资源页提醒）；
// 都没开的照常生效，下次同步会改回；重启只改 Pod 模板上的注解（不在 git 里），不受影响。
// 不归 Argo 管或对象不在快照里时为 nil
func ArgoFor(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanArgo {
	return argoOf(snap, c)
}

// revertsSoon 集群里对清单字段的改动会不会很快被改回 git 里的样子：自动纠偏马上拉回；
// 自动同步在 git 有新提交时同步（应用处于不同步状态，任何新提交都会触发），改动随之被改回
func revertsSoon(app *cluster.ArgoApp) bool {
	return app.SelfHeal || app.AutoSync
}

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
	out.AutoSync, out.SelfHeal, out.RepoURL, out.Path = app.AutoSync, app.SelfHeal, withoutCredentials(app.RepoURL), app.Path
	for _, e := range edits {
		ignored := app.Ignores("apps", w.kind, w.namespace, w.name, e.pointer)
		switch {
		case ignored && app.RespectIgnoreDifferences:
			continue // 同步时也不改写：改了留得住，不用去 git 改
		case !ignored && revertsSoon(app):
			out.Blocked = true
		}
		out.GitEdits = append(out.GitEdits, e.PlanGitEdit)
	}
	out.Reverted = !out.Blocked && len(out.GitEdits) > 0
	return out
}

// withoutCredentials 去掉 http(s) 仓库地址里的用户名与令牌：这个地址会显示在页面上、写进通知。别的写法（ssh）原样返回
func withoutCredentials(repo string) string {
	u, err := url.Parse(repo)
	if err != nil || u.User == nil || (u.Scheme != "https" && u.Scheme != "http") {
		return repo
	}
	u.User = nil
	return u.String()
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
