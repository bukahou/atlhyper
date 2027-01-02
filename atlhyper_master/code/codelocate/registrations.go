package codelocate

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/store/database"
)

// MaxRegistrationItems 一次最多登记几项
const MaxRegistrationItems = 50

// 登记不合格的原因（InvalidRegistrationError.Code）
const (
	RegInvalidName        = "invalid_name"
	RegInvalidEnvironment = "invalid_environment"
	RegInvalidRepo        = "invalid_repo"
	RegInvalidSubdir      = "invalid_subdir"
	RegDuplicate          = "duplicate"
	RegTooMany            = "too_many"
	RegServiceNotSeen     = "service_not_seen"
)

// InvalidRegistrationError 第几项不合格（Index 从 0 起；RegTooMany 时为 -1）；一项不合格时整批都不写
type InvalidRegistrationError struct {
	Index int
	Code  string
}

func (e *InvalidRegistrationError) Error() string {
	return fmt.Sprintf("第 %d 项登记不合格：%s", e.Index, e.Code)
}

// RegistrationInput 一项登记
type RegistrationInput struct {
	Namespace, Service string
	// Environment nil = 各环境都算；"" = 只对没报环境的
	Environment *string
	Repo        string // owner/name（GitHub）
	Subdir      string
}

// Register 一批登记（执行方自己守门：名字、仓库、子目录的格式，服务在这个集群里见过或有同名工作负载）；一项不合格时整批不写。
// 照存但要人看一眼的写进警告：私有且不在可读名单里、确认不了能不能读、与自动发现的仓库不同
func (l *Locator) Register(ctx context.Context, clusterID string, items []RegistrationInput) (*model.CodeRegistrationResult, error) {
	if len(items) == 0 || len(items) > MaxRegistrationItems {
		return nil, &InvalidRegistrationError{Index: -1, Code: RegTooMany}
	}
	in, err := l.inputs(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	now := l.now().UTC()
	rows := make([]database.CodeRegistration, 0, len(items))
	seenKeys := map[string]bool{}
	for i, it := range items {
		repo, code := validateRegistration(it)
		if code != "" {
			return nil, &InvalidRegistrationError{Index: i, Code: code}
		}
		k := regKey(it.Namespace, it.Service, it.Environment)
		if seenKeys[k] {
			return nil, &InvalidRegistrationError{Index: i, Code: RegDuplicate}
		}
		seenKeys[k] = true
		if !in.serviceKnown(it.Namespace, it.Service) {
			return nil, &InvalidRegistrationError{Index: i, Code: RegServiceNotSeen}
		}
		subdir, _ := source.CleanSubdir(it.Subdir)
		rows = append(rows, database.CodeRegistration{Namespace: it.Namespace, Service: it.Service, Env: it.Environment,
			Repo: repo.FullName, Subdir: subdir, CreatedAt: now, UpdatedAt: now})
	}
	out := &model.CodeRegistrationResult{Items: []model.CodeRegistrationView{}, Warnings: []model.CodeRegistrationWarning{}}
	for i, r := range rows {
		if code := l.readWarning(ctx, r.Repo); code != "" {
			out.Warnings = append(out.Warnings, model.CodeRegistrationWarning{Index: i, Code: code})
		}
		if l.differsFromDiscovered(in, r) {
			out.Warnings = append(out.Warnings, model.CodeRegistrationWarning{Index: i, Code: model.CodeWarnDiffersFromDiscovered})
		}
	}
	if err := l.d.Registrations.Upsert(ctx, rows); err != nil {
		return nil, fmt.Errorf("写代码来源的登记: %w", err)
	}
	for i := range rows {
		out.Items = append(out.Items, *registrationView(&rows[i]))
	}
	return out, nil
}

// Unregister 删一条登记（env 为 nil 删「各环境都算」那条）；没有时 ErrRegistrationNotFound
func (l *Locator) Unregister(ctx context.Context, namespace, service string, env *string) error {
	ok, err := l.d.Registrations.Delete(ctx, namespace, service, env)
	if err != nil {
		return fmt.Errorf("删代码来源的登记: %w", err)
	}
	if !ok {
		return ErrRegistrationNotFound
	}
	return nil
}

// validateRegistration 格式校验；返回认出的仓库，不合格时返回原因码
func validateRegistration(it RegistrationInput) (source.Repo, string) {
	if !source.ValidName(it.Namespace) || !source.ValidName(it.Service) {
		return source.Repo{}, RegInvalidName
	}
	if it.Environment != nil && *it.Environment != "" && !source.ValidEnvironment(*it.Environment) {
		return source.Repo{}, RegInvalidEnvironment
	}
	repo, ok := source.ParseRepoName(it.Repo)
	if !ok {
		return source.Repo{}, RegInvalidRepo
	}
	if _, ok := source.CleanSubdir(it.Subdir); !ok {
		return source.Repo{}, RegInvalidSubdir
	}
	return repo, ""
}

func regKey(ns, svc string, env *string) string {
	if env == nil {
		return ns + "\x00" + svc + "\x00*"
	}
	return ns + "\x00" + svc + "\x00=" + *env
}

// serviceKnown 这个集群里见过这个服务（任一环境），或落点里有同名的工作负载（服务名默认取工作负载名）
func (in *inputs) serviceKnown(namespace, name string) bool {
	if in.anySeen(namespace, name) {
		return true
	}
	if in.snap == nil {
		return false
	}
	r := serviceresolve.Of(in.snap)
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		if r.HasWorkload(namespace, kind, name) {
			return true
		}
	}
	return false
}

// readWarning 仓库能不能读的警告：能读、没连 GitHub 时为空
func (l *Locator) readWarning(ctx context.Context, repo string) string {
	if l.d.Readability == nil {
		return ""
	}
	switch l.d.Readability.Readability(ctx, repo) {
	case model.CodeReadablePrivateNotAllowed:
		return model.CodeWarnPrivateNotAllowed
	case model.CodeReadableUnknown:
		return model.CodeWarnRepoUnknown
	}
	return ""
}

// differsFromDiscovered 这条登记算数的那几个见过的服务里，有自动发现（镜像标注、资源属性）的仓库与它不同的
func (l *Locator) differsFromDiscovered(in *inputs, r database.CodeRegistration) bool {
	regRepo, _ := source.ParseRepoName(r.Repo)
	bare := *in
	bare.regs = nil
	for id := range in.seen {
		if id.Namespace != r.Namespace || id.Name != r.Service || (r.Env != nil && *r.Env != id.Environment) {
			continue
		}
		v := l.compute(&bare, id).view
		if (v.RepoBasis == source.BasisImage || v.RepoBasis == source.BasisResource) &&
			!source.SameRepo(source.Repo{FullName: v.Repo, URL: v.RepoURL}, regRepo) {
			return true
		}
	}
	return false
}
