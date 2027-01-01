package codechanges

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("CodeChanges")

const (
	// Lookback 发布往前多找多久（出错往往在发布之后一阵）
	Lookback = 24 * time.Hour
	// MaxWindow 时间段最长多久
	MaxWindow = 7 * 24 * time.Hour
	// maxReleases 最多列几次发布；maxWindowCommits 退回按时间时最多列几个提交
	maxReleases      = 5
	maxWindowCommits = 30
)

// Service CodeChanges 的实现
type Service struct {
	github    GitHubCommits
	scope     RepoScope
	sources   RepoLocator
	changes   ChangeLister
	snapshots SnapshotReader
}

// NewCodeChangeService 创建代码改动服务
func NewCodeChangeService(d Deps) *Service {
	return &Service{github: d.GitHub, scope: d.Scope, sources: d.Sources, changes: d.Changes, snapshots: d.Snapshots}
}

// workloadKinds 能按工作负载问的类型（实体键中间一段）→ K8s 类型
var workloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

// Changes 见 CodeChanges
func (s *Service) Changes(ctx context.Context, q Query) (*model.CodeChanges, error) {
	if q.Workload != "" {
		parts := strings.SplitN(q.Workload, "/", 3)
		if len(parts) != 3 || parts[0] == "" || parts[2] == "" || workloadKinds[parts[1]] == "" {
			return nil, fmt.Errorf("%w：workload 要写成 命名空间/deployment|statefulset|daemonset/名字", ErrInvalidQuery)
		}
	}
	if q.ClusterID == "" || (q.Workload == "" && (q.Namespace == "" || q.Service == "")) || !q.From.Before(q.To) || q.To.Sub(q.From) > MaxWindow {
		return nil, fmt.Errorf("%w：要给集群、命名空间与服务（或工作负载），起止最多 %s", ErrInvalidQuery, MaxWindow)
	}
	out := &model.CodeChanges{Method: model.CodeNone, From: stamp(q.From), To: stamp(q.To), Releases: []model.CodeRelease{}, Commits: []model.CodeCommit{}}
	if s.github == nil {
		out.Reason = model.CodeNoGitHub
		return out, nil
	}
	snap := s.snapshot(q.ClusterID)
	choice, err := s.repoOf(ctx, q)
	if err != nil {
		return nil, err
	}
	repo := choice.Repo
	if repo == "" {
		out.Reason = model.CodeNoRepo
		return out, nil
	}
	out.Repo = repo
	if err := s.scope.Check(ctx, repo); err != nil {
		out.Reason = model.CodeRepoNotAllowed
		return out, nil
	}
	workloads := workloadKeysOf(snap, q)
	releases, err := s.releases(ctx, q, workloads)
	if err != nil {
		return nil, err
	}
	compareFailed, sameCommit := false, 0
	for _, r := range releases {
		from, to := source.RevisionOfImageRef(r.FromImage), source.RevisionOfImageRef(r.ToImage)
		if from != "" && from == to {
			sameCommit++
			continue
		}
		if from == "" || to == "" {
			continue
		}
		rng, err := s.github.CompareCommits(ctx, repo, from, to)
		if errors.Is(err, codehost.ErrNotFound) {
			// 标签末尾形状像提交号、仓库里却没有（日期、构建号这类纯数字）：同「标签里没有提交号」
			log.Info("镜像标签末尾不是仓库里的提交，这次发布不按提交号比较", "repo", repo, "from", from, "to", to)
			continue
		}
		if err != nil {
			log.Warn("比较两版的提交失败，退回按时间列", "repo", repo, "from", from, "to", to, "err", err)
			compareFailed = true
			break
		}
		r.Commits, r.Truncated = commitsOf(rng.Commits, true), rng.Truncated
		out.Releases = append(out.Releases, r)
	}
	if compareFailed {
		out.Releases = []model.CodeRelease{} // 只列出一部分发布会让没列出的那几次看着像没有改动：整张改成按时间列
	} else if len(out.Releases) > 0 {
		out.Method = model.CodeByRelease
		return out, nil
	}
	switch {
	case compareFailed:
		out.Reason = model.CodeGitHubFailed
	case len(workloads) == 0:
		out.Reason = model.CodeNoWorkload
	case len(releases) == 0:
		out.Reason = model.CodeNoRelease
	case sameCommit == len(releases):
		out.Reason = model.CodeSameCommit
	default:
		out.Reason = model.CodeNoCommitInTag
	}
	if q.ReleaseOnly {
		return out, nil
	}
	commits, err := s.github.ListCommits(ctx, repo, codehost.CommitQuery{Ref: choice.Revision, Since: q.From.Add(-Lookback), Until: q.To, Limit: maxWindowCommits})
	if err == nil && choice.Revision != "" {
		out.Revision, out.RevisionBasis = choice.Revision, choice.RevisionBasis
	}
	if err != nil && choice.Revision != "" {
		// 线上提交在仓库里查不到（版本号末尾只是形状像提交号）：按默认分支列
		log.Info("按线上提交列不出来，按默认分支列", "repo", repo, "revision", choice.Revision, "err", err)
		commits, err = s.github.ListCommits(ctx, repo, codehost.CommitQuery{Since: q.From.Add(-Lookback), Until: q.To, Limit: maxWindowCommits})
	}
	if err != nil {
		log.Warn("按时间列提交失败", "repo", repo, "err", err)
		out.Reason = model.CodeGitHubFailed
		return out, nil
	}
	out.Method, out.Commits = model.CodeByTimeWindow, commitsOf(commits, false)
	return out, nil
}

// snapshot 集群的最新快照；没有或读不到时为 nil（认不出工作负载，只按名字对仓库）
func (s *Service) snapshot(clusterID string) *cluster.ClusterSnapshot {
	snap, err := s.snapshots.GetSnapshot(clusterID)
	if err != nil {
		return nil
	}
	return snap
}

// repoOf 服务（或工作负载）的仓库与线上提交（代码来源，见 codelocate）；没有时 Repo 为空串
func (s *Service) repoOf(ctx context.Context, q Query) (codelocate.RepoChoice, error) {
	var choice codelocate.RepoChoice
	var err error
	if q.Workload != "" {
		choice, err = s.sources.RepoForWorkload(ctx, q.ClusterID, q.Workload)
	} else {
		choice, err = s.sources.RepoForService(ctx, q.ClusterID, q.Namespace, q.Service, q.Env)
	}
	if err != nil {
		return choice, fmt.Errorf("读代码来源: %w", err)
	}
	return choice, nil
}

// landingKey 服务按服务名对应规则认到的工作负载的实体键（落点的 K8s 命名空间/类型/名字）；认不出为空串
func landingKey(snap *cluster.ClusterSnapshot, namespace, service string, env *string) string {
	t := serviceresolve.Of(snap).ResolveServiceEnv(namespace, service, env)
	if t.Workload == "" {
		return ""
	}
	return aiops.EntityKey(t.K8sNamespace, strings.ToLower(t.Kind), t.Workload)
}

// workloadKeysOf 要找发布的工作负载（实体键）：按工作负载问时就是它；按服务问时按服务名对应规则认（副本为 0 也认得出），
// Pod 不全属于同一个工作负载时取它们各自的；认不出或没有快照时为空
func workloadKeysOf(snap *cluster.ClusterSnapshot, q Query) []string {
	if q.Workload != "" {
		return []string{q.Workload}
	}
	if snap == nil {
		return nil
	}
	if key := landingKey(snap, q.Namespace, q.Service, q.Env); key != "" {
		return []string{key} // 工作负载在落点的 K8s 命名空间里
	}
	return workloadsOf(snap, q.Namespace, q.Service)
}

// releases 这些工作负载在 [From − Lookback, To] 里的发布（每个换了镜像的容器一条），新的在前，最多 maxReleases 条
func (s *Service) releases(ctx context.Context, q Query, workloads []string) ([]model.CodeRelease, error) {
	var out []model.CodeRelease
	for _, key := range workloads {
		from := q.From.Add(-Lookback)
		if q.ReleaseOnly {
			from = q.From
		}
		resp, err := s.changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: q.ClusterID, From: from, To: q.To.Add(time.Second),
			EntityKey: key, Kinds: []string{"rollout"}, Limit: maxReleases})
		if err != nil {
			return nil, fmt.Errorf("读发布记录: %w", err)
		}
		for _, it := range resp.Items {
			var detail struct {
				Images []struct{ Container, From, To string } `json:"images"`
			}
			if json.Unmarshal(it.Detail, &detail) != nil {
				continue
			}
			for _, img := range detail.Images {
				out = append(out, model.CodeRelease{At: it.At, Workload: key, Container: img.Container, FromImage: img.From, ToImage: img.To,
					Commits: []model.CodeCommit{}})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At }) // RFC 3339（UTC）按字面即按时间
	if len(out) > maxReleases {
		out = out[:maxReleases]
	}
	return out, nil
}

// workloadsOf 服务的 Pod 各自所属的工作负载（实体键，ReplicaSet 换成它的 Deployment）：按 Pod 所在的 K8s 命名空间认，
// 与服务的命名空间是两回事
func workloadsOf(snap *cluster.ClusterSnapshot, namespace, service string) []string {
	seen := map[string]bool{}
	var keys []string
	for _, p := range serviceresolve.Of(snap).ServicePods(namespace, service) {
		kind, name := serviceresolve.Of(snap).PodWorkload(p.Summary.Namespace, p.Summary.Name)
		if name == "" {
			continue
		}
		key := aiops.EntityKey(p.Summary.Namespace, strings.ToLower(kind), name)
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// commitsOf 只留说明的第一行、提交号前 7 位；oldestFirst 时倒成新的在前
func commitsOf(in []codehost.Commit, oldestFirst bool) []model.CodeCommit {
	out := make([]model.CodeCommit, 0, len(in))
	for _, c := range in {
		sha := c.SHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		out = append(out, model.CodeCommit{SHA: sha, Title: c.Title(), Author: c.Author, At: stamp(c.Date), URL: c.URL})
	}
	if oldestFirst {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

var _ CodeChanges = (*Service)(nil)
