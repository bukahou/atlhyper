// 按服务问代码时用哪个服务、哪个环境：读片段、提交、修改历史，AI 读代码的工具与「代码来源」都经这里，规则只有一处
package codelocate

import (
	"context"
	"errors"
	"strings"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
)

var (
	// ErrEnvironmentRequired 这个服务在几个环境里跑的代码不一样（或说不准一样），没说要看哪一个
	ErrEnvironmentRequired = errors.New("environment_required")
	// ErrEnvironmentUnknown 见过这个服务，但没在给的这个环境里见过
	ErrEnvironmentUnknown = errors.New("environment_unknown")
)

// ServiceEnvironment 这个服务的一个环境与它线上的提交（前 7 位；几个版本同时在线、认不出时为空）
type ServiceEnvironment struct {
	Environment, Revision string
}

// ServiceEnvError 环境没定下来：Kind 是 ErrEnvironmentRequired 或 ErrEnvironmentUnknown，Environments 列出这个服务有哪几个环境
type ServiceEnvError struct {
	Kind         error
	Environments []ServiceEnvironment
}

func (e *ServiceEnvError) Error() string {
	parts := make([]string, 0, len(e.Environments))
	for _, x := range e.Environments {
		parts = append(parts, x.Environment)
	}
	return e.Kind.Error() + ": " + strings.Join(parts, ", ")
}

func (e *ServiceEnvError) Unwrap() error { return e.Kind }

// idsNamed 名字对得上的服务（各环境）：先按链路里的名字；没有时按 K8s Service 名认到链路里的服务（serviceresolve.TracedIdentityOf，
// 落在哪个环境就只给那个环境）。都对不上为空
func (in *inputs) idsNamed(namespace, name string) []ServiceID {
	var ids []ServiceID
	for _, id := range in.ids {
		if id.Namespace == namespace && id.Name == name {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 || in.snap == nil {
		return ids
	}
	traced, ok := serviceresolve.Of(in.snap).TracedIdentityOf(namespace, name)
	if !ok {
		return nil
	}
	for _, id := range in.ids {
		if id.Namespace == traced.Namespace && id.Name == traced.Name && (traced.Env == "" || id.Environment == traced.Env) {
			ids = append(ids, id)
		}
	}
	return ids
}

// serviceIDs 按服务问时算哪几个：env 为 nil = 没说环境（各环境都算）；说了的只给那个环境。
// 没见过也没登记时 ErrServiceNotFound；见过、不在这个环境时 ErrEnvironmentUnknown（列出有哪几个）
func (l *Locator) serviceIDs(in *inputs, namespace, name string, env *string) ([]ServiceID, error) {
	ids := in.idsNamed(namespace, name)
	if len(ids) == 0 {
		return nil, ErrServiceNotFound
	}
	if env == nil {
		return ids, nil
	}
	for _, id := range ids {
		if id.Environment == *env {
			return []ServiceID{id}, nil
		}
	}
	return nil, &ServiceEnvError{Kind: ErrEnvironmentUnknown, Environments: l.environmentsOf(in, ids)}
}

// oneService 按服务读代码时用的那一个：没说环境时，只有一个环境就是它，几个环境跑的是同一份代码（同仓库、同提交）取第一个；
// 不是同一份时不替调用方挑（ErrEnvironmentRequired，列出各环境与线上提交）
func (l *Locator) oneService(in *inputs, namespace, name string, env *string) (ServiceID, error) {
	ids, err := l.serviceIDs(in, namespace, name, env)
	if err != nil {
		return ServiceID{}, err
	}
	for _, id := range ids[1:] {
		if !sameCode(l.compute(in, ids[0]).view, l.compute(in, id).view) {
			return ServiceID{}, &ServiceEnvError{Kind: ErrEnvironmentRequired, Environments: l.environmentsOf(in, ids)}
		}
	}
	return ids[0], nil
}

// sameCode 两个环境跑的是不是同一份代码：同一个仓库与目录，线上各只有一个提交且相同。两边都不知道仓库时也算（读不了的原因一样）
func sameCode(a, b model.ServiceCodeSource) bool {
	if a.Repo != b.Repo || a.RepoURL != b.RepoURL || a.Subdir != b.Subdir {
		return false
	}
	if a.Repo == "" && a.RepoURL == "" {
		return true
	}
	return len(a.Live.Revisions) == 1 && len(b.Live.Revisions) == 1 && sameRevision(a.Live.Revisions[0].Revision, b.Live.Revisions[0].Revision)
}

func (l *Locator) environmentsOf(in *inputs, ids []ServiceID) []ServiceEnvironment {
	out := make([]ServiceEnvironment, 0, len(ids))
	for _, id := range ids {
		e := ServiceEnvironment{Environment: id.Environment}
		if revs := l.compute(in, id).view.Live.Revisions; len(revs) == 1 {
			e.Revision = codehost.ShortSHA(revs[0].Revision)
		}
		out = append(out, e)
	}
	return out
}

// ServiceSources 一个服务的代码来源（一览里它的那几行，带能不能读）：没说环境时各环境都列
func (l *Locator) ServiceSources(ctx context.Context, clusterID, namespace, name string, env *string) ([]model.ServiceCodeSource, error) {
	in, err := l.inputs(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	ids, err := l.serviceIDs(in, namespace, name, env)
	if err != nil {
		return nil, err
	}
	rows := make([]model.ServiceCodeSource, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, l.compute(in, id).view)
	}
	l.fillReadable(ctx, rows)
	return rows, nil
}
