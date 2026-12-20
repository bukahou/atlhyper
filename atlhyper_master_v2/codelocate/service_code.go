package codelocate

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"

	"AtlHyper/atlhyper_master_v2/codelocate/origin"
	"AtlHyper/atlhyper_master_v2/codelocate/source"
	"AtlHyper/atlhyper_master_v2/model"
)

// serviceCode 一个服务能读的代码来源：仓库、线上各 Pod 的提交、落点、版本历史
type serviceCode struct {
	c        computed
	repo     string
	subdir   string
	private  bool
	reason   string // 读不了时的原因码（model.CodeLoc*）；能读为空
	revBasis string
}

// codeOf 算这个服务的代码来源，并问一次能不能读（与设置页同一条规则）
func (l *Locator) codeOf(ctx context.Context, in *inputs, id ServiceID) serviceCode {
	c := l.compute(in, id)
	sc := serviceCode{c: c, repo: c.view.Repo, subdir: c.view.Subdir}
	switch {
	case c.view.Repo == "" && c.view.RepoURL == "":
		sc.reason = model.CodeLocNoCodeSource
	case c.view.Repo == "" || l.d.Code == nil || l.d.Readability == nil:
		sc.reason = model.CodeLocRepoNotReadable // 不在 GitHub，或没连 GitHub
	default:
		if l.d.Readability.Readability(ctx, c.view.Repo) != model.CodeReadableOK {
			sc.reason = model.CodeLocRepoNotReadable
		}
	}
	if sc.reason == "" && l.d.Visibility != nil {
		p, err := l.d.Visibility.Private(ctx, sc.repo)
		sc.private = p || err != nil // 确认不了时按私有记审计
	}
	return sc
}

// liveRevision 线上的提交：只有一个时给它；滚动发布中、认不出时为空
func (sc serviceCode) liveRevision() (rev, basis string) {
	if len(sc.c.view.Live.Revisions) == 1 {
		return sc.c.view.Live.Revisions[0].Revision, sc.c.view.Live.Revisions[0].Basis
	}
	return "", ""
}

// seenRevision 版本历史的一行（应用容器的、认出了提交的）：哪个提交、镜像标签、在线的那段时间
type seenRevision struct {
	Revision, Basis, Tag string
	FirstSeen, LastSeen  time.Time
}

// historySeen 落点工作负载的版本历史（只取应用容器的、认得出提交的行；顺序同库里给的）
func (l *Locator) historySeen(ctx context.Context, clusterID string, sc serviceCode) []seenRevision {
	t := sc.c.target
	if t.Workload == "" || l.d.History == nil {
		return nil
	}
	rows, err := l.d.History.ListWorkloadRevisions(ctx, clusterID, t.K8sNamespace, t.Kind, t.Workload, historyRows)
	if err != nil {
		log.Warn("读版本历史失败", "workload", t.Workload, "err", err)
		return nil
	}
	var containers []string
	for _, p := range sc.c.pods {
		if p.Container != "" && !slices.Contains(containers, p.Container) {
			containers = append(containers, p.Container)
		}
	}
	out := make([]seenRevision, 0, len(rows))
	for _, r := range rows {
		if len(containers) > 0 && !slices.Contains(containers, r.Container) {
			continue
		}
		if rev, basis := l.revisionOfHistoryRow(r, sc.c.platform); rev != "" {
			out = append(out, seenRevision{Revision: rev, Basis: basis, Tag: source.ImageTag(r.ImageRef), FirstSeen: r.FirstSeen, LastSeen: r.LastSeen})
		}
	}
	return out
}

// history 落点工作负载的版本历史（应用容器的；按第一次看到的时刻从旧到新），给包含关系查找用
func (l *Locator) history(ctx context.Context, clusterID string, sc serviceCode) []origin.Revision {
	seen := l.historySeen(ctx, clusterID, sc)
	out := make([]origin.Revision, 0, len(seen))
	for _, r := range seen {
		out = append(out, origin.Revision{Revision: r.Revision, FirstSeen: r.FirstSeen})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FirstSeen.Before(out[j].FirstSeen) })
	return out
}

// revisionAllowed 给的提交是这个服务线上或版本历史里出现过的（片段只能按服务跑过的提交读，⛔ 不收任意提交）
func revisionAllowed(sc serviceCode, hist []origin.Revision, rev string) bool {
	same := func(known string) bool {
		return known != "" && (strings.HasPrefix(known, rev) || strings.HasPrefix(rev, known))
	}
	for _, r := range sc.c.view.Live.Revisions {
		if same(r.Revision) {
			return true
		}
	}
	for _, h := range hist {
		if same(h.Revision) {
			return true
		}
	}
	return false
}

// workloadKey 落点工作负载的实体键（K8s命名空间/类型小写/名字）；认不出为空串
func (sc serviceCode) workloadKey() string {
	t := sc.c.target
	if t.Workload == "" {
		return ""
	}
	return aiops.EntityKey(t.K8sNamespace, strings.ToLower(t.Kind), t.Workload)
}

// resolve 线上提交 → 完整提交号
func (l *Locator) resolve(ctx context.Context, repo, rev string) (string, error) {
	return l.d.Code.ResolveCommit(ctx, repo, rev)
}

// shortSHA 提交号前 7 位
func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
