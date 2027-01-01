// Package codelocate 定位到代码：服务 → 代码来源 → 线上提交（后续：出错的文件与行、这几行的历史）。
// 对外只认 Locator（Facade）；规则在子包：source（来源与合并）、imagemeta（镜像标注）、live（线上版本与版本历史）。
// 页面、AI 工具、代码改动都读这一份（⛔ 不另按登记找仓库）。
package codelocate

import (
	"context"
	"errors"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 错误
var (
	// ErrServiceNotFound 这个集群里没见过这个服务，也没有它的登记
	ErrServiceNotFound = errors.New("没见过这个服务")
	// ErrRegistrationNotFound 要删的登记不存在
	ErrRegistrationNotFound = errors.New("没有这条登记")
)

// RegistrationStore 人工登记（database.CodeRegistrationRepository 满足）
type RegistrationStore interface {
	List(ctx context.Context) ([]database.CodeRegistration, error)
	Upsert(ctx context.Context, rows []database.CodeRegistration) error
	Delete(ctx context.Context, namespace, service string, env *string) (bool, error)
}

// ImageLookup 镜像标注的缓存（imagemeta.Cache 满足；只查，⛔ 不发请求）
type ImageLookup interface {
	Lookup(digest string, p imagemeta.Platform) (imagemeta.Meta, bool)
}

// HistoryReader 工作负载的版本历史（database.CodeLocateRepository 满足）
type HistoryReader interface {
	ListWorkloadRevisions(ctx context.Context, clusterID, k8sNamespace, kind, workload string, limit int) ([]database.WorkloadRevision, error)
}

// RepoReadability GitHub 上的仓库能不能读（model.CodeReadable*；aitools.GitHubRepoScope 满足，可见性有缓存）
type RepoReadability interface {
	Readability(ctx context.Context, repo string) string
}

// Deps 依赖；Readability、Code 为 nil = 没连 GitHub；Errors 为 nil = 没接错误合并
type Deps struct {
	Snapshots     SnapshotReader
	Registrations RegistrationStore
	Images        ImageLookup
	History       HistoryReader
	Readability   RepoReadability
	// Code 读仓库（目录树、文件、追溯、提交、比较）；Visibility 仓库是不是私有（私有仓库的代码每次读都记审计）
	Code       codehost.CodeHost
	Visibility RepoVisibility
	Errors     ErrorEvidenceReader
}

// readabilityTimeout 一次查询里查仓库能不能读的总时限（可见性有 10 分钟缓存，第一次才真的去问）
const readabilityTimeout = 5 * time.Second

// Locator 定位到代码的对外入口
type Locator struct {
	d   Deps
	now func() time.Time
}

// NewCodeLocator 创建
func NewCodeLocator(d Deps) *Locator { return &Locator{d: d, now: time.Now} }

// Sources 一个集群的服务的代码来源：见过的服务（每个环境一行）+ 只有登记的；缺来源的在前（none → partial → found），带汇总。
// 各仓库能不能读会问 GitHub（可见性有缓存）
func (l *Locator) Sources(ctx context.Context, clusterID string) (*model.CodeSourceList, error) {
	return l.sources(ctx, clusterID, true)
}

// SourceFacts 与 Sources 相同，只是不问 GitHub（readable 只给本地说得清的 no_repo / not_supported，其余为 unknown）：
// 接入体检这类只看依据、0 级也能打开的地方用，⛔ 不让它们触发外部调用
func (l *Locator) SourceFacts(ctx context.Context, clusterID string) (*model.CodeSourceList, error) {
	return l.sources(ctx, clusterID, false)
}

func (l *Locator) sources(ctx context.Context, clusterID string, askGitHub bool) (*model.CodeSourceList, error) {
	in, err := l.inputs(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	rows := make([]model.ServiceCodeSource, 0, len(in.ids))
	for _, id := range in.ids {
		rows = append(rows, l.compute(in, id).view)
	}
	if askGitHub {
		l.fillReadable(ctx, rows)
	} else {
		fillLocalReadable(rows)
	}
	sort.SliceStable(rows, func(i, j int) bool { return stateRank[rows[i].State] < stateRank[rows[j].State] })
	out := &model.CodeSourceList{Data: rows}
	for _, r := range rows {
		out.Summary.Services++
		switch r.State {
		case model.CodeStateFound:
			out.Summary.Found++
		case model.CodeStatePartial:
			out.Summary.Partial++
		default:
			out.Summary.None++
		}
		if r.Conflict != nil {
			out.Summary.Conflicts++
		}
	}
	return out, nil
}

var stateRank = map[string]int{model.CodeStateNone: 0, model.CodeStatePartial: 1, model.CodeStateFound: 2}

// Source 一个服务的代码来源，多 Pod、证据与版本历史；用哪个环境见 oneService（env 为 nil = 没说）
func (l *Locator) Source(ctx context.Context, clusterID, namespace, name string, env *string) (*model.ServiceCodeSourceDetail, error) {
	in, err := l.inputs(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	id, err := l.oneService(in, namespace, name, env)
	if err != nil {
		return nil, err
	}
	c := l.compute(in, id)
	rows := []model.ServiceCodeSource{c.view}
	l.fillReadable(ctx, rows)
	out := &model.ServiceCodeSourceDetail{Source: rows[0], K8sNamespace: c.target.K8sNamespace, Workload: c.target.WorkloadKey(),
		Pods: c.pods, Evidence: c.evidence, History: []model.CodeRevisionHistory{}}
	if c.target.Workload != "" && l.d.History != nil {
		hist, err := l.d.History.ListWorkloadRevisions(ctx, clusterID, c.target.K8sNamespace, c.target.Kind, c.target.Workload, model.CodeHistoryLimit)
		if err != nil {
			return nil, err
		}
		out.History = l.historyOf(hist, c.platform)
	}
	return out, nil
}

// fillLocalReadable 不问 GitHub 时能说的：没有仓库、不在 GitHub；其余为 unknown
func fillLocalReadable(rows []model.ServiceCodeSource) {
	for i := range rows {
		switch r := &rows[i]; {
		case r.Repo == "" && r.RepoURL == "":
			r.Readable = model.CodeReadableNoRepo
		case r.Repo == "":
			r.Readable = model.CodeReadableNotSupported
		default:
			r.Readable = model.CodeReadableUnknown
		}
	}
}

// fillReadable 每个仓库问一次能不能读（总时限 readabilityTimeout；超时的按 unknown）
func (l *Locator) fillReadable(ctx context.Context, rows []model.ServiceCodeSource) {
	ctx, cancel := context.WithTimeout(ctx, readabilityTimeout)
	defer cancel()
	cache := map[string]string{}
	for i := range rows {
		r := &rows[i]
		switch {
		case r.Repo == "" && r.RepoURL == "":
			r.Readable = model.CodeReadableNoRepo
		case r.Repo == "":
			r.Readable = model.CodeReadableNotSupported
		case l.d.Readability == nil:
			r.Readable = model.CodeReadableNoGitHub
		default:
			v, ok := cache[r.Repo]
			if !ok {
				v = l.d.Readability.Readability(ctx, r.Repo)
				cache[r.Repo] = v
			}
			r.Readable = v
		}
	}
}
