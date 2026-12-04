package codechanges

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/atlhyper_master_v2/model"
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
	repos     RepoMappings
	changes   ChangeLister
	snapshots SnapshotReader
}

// NewCodeChangeService 创建代码改动服务
func NewCodeChangeService(d Deps) *Service {
	return &Service{github: d.GitHub, scope: d.Scope, repos: d.Repos, changes: d.Changes, snapshots: d.Snapshots}
}

// tagSHA 镜像标签末尾的提交号：前面是开头或「-」，7–40 位十六进制（dev-2c6be38、v1.0.0-53f203a、整串提交号）
var tagSHA = regexp.MustCompile(`(?:^|-)([0-9a-f]{7,40})$`)

// shaOfImage 镜像标签里的提交号；没有标签、按摘要引用、标签末尾不是提交号时为空
func shaOfImage(image string) string {
	if strings.Contains(image, "@") {
		return ""
	}
	slash := strings.LastIndex(image, "/")
	colon := strings.LastIndex(image, ":")
	if colon <= slash {
		return "" // 冒号在仓库地址的端口里，没有标签
	}
	if m := tagSHA.FindStringSubmatch(image[colon+1:]); m != nil {
		return m[1]
	}
	return ""
}

// Changes 见 CodeChanges
func (s *Service) Changes(ctx context.Context, q Query) (*model.CodeChanges, error) {
	if q.ClusterID == "" || q.Namespace == "" || q.Service == "" || !q.From.Before(q.To) || q.To.Sub(q.From) > MaxWindow {
		return nil, fmt.Errorf("%w：要给集群、命名空间、服务，起止最多 %s", ErrInvalidQuery, MaxWindow)
	}
	out := &model.CodeChanges{Method: model.CodeNone, From: stamp(q.From), To: stamp(q.To), Releases: []model.CodeRelease{}, Commits: []model.CodeCommit{}}
	if s.github == nil {
		out.Reason = model.CodeNoGitHub
		return out, nil
	}
	repo, err := s.repoOf(ctx, q.Namespace, q.Service)
	if err != nil {
		return nil, err
	}
	if repo == "" {
		out.Reason = model.CodeNoRepo
		return out, nil
	}
	out.Repo = repo
	if err := s.scope.Check(ctx, repo); err != nil {
		out.Reason = model.CodeRepoNotAllowed
		return out, nil
	}
	releases, err := s.releases(ctx, q)
	if err != nil {
		return nil, err
	}
	compareFailed := false
	for _, r := range releases {
		from, to := shaOfImage(r.FromImage), shaOfImage(r.ToImage)
		if from == "" || to == "" || from == to {
			continue
		}
		rng, err := s.github.CompareCommits(ctx, repo, from, to)
		if github.IsNotFound(err) {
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
	if q.ReleaseOnly {
		out.Reason = model.CodeNoCommitInTag
		if compareFailed {
			out.Reason = model.CodeGitHubFailed
		}
		return out, nil
	}
	commits, err := s.github.ListCommitsInRange(ctx, repo, "", q.From.Add(-Lookback), q.To, maxWindowCommits)
	if err != nil {
		log.Warn("按时间列提交失败", "repo", repo, "err", err)
		out.Reason = model.CodeGitHubFailed
		return out, nil
	}
	out.Method, out.Commits = model.CodeByTimeWindow, commitsOf(commits, false)
	return out, nil
}

// repoOf 服务对应的仓库（GitHub 设置里的映射）；没有为空串
func (s *Service) repoOf(ctx context.Context, namespace, service string) (string, error) {
	rows, err := s.repos.ListRepoServices(ctx)
	if err != nil {
		return "", fmt.Errorf("读仓库与服务的对应: %w", err)
	}
	for _, r := range rows {
		if r.Namespace == namespace && r.Service == service {
			return r.Repo, nil
		}
	}
	return "", nil
}

// releases 服务的工作负载在 [From − Lookback, To] 里的发布（每个换了镜像的容器一条），新的在前，最多 maxReleases 条
func (s *Service) releases(ctx context.Context, q Query) ([]model.CodeRelease, error) {
	snap, err := s.snapshots.GetSnapshot(q.ClusterID)
	if err != nil || snap == nil {
		return nil, nil // 没有快照：认不出工作负载，退回按时间
	}
	var out []model.CodeRelease
	for _, key := range workloadsOf(snap, q.Namespace, q.Service) {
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

// workloadsOf 服务的 Pod 所属的工作负载（实体键，ReplicaSet 换成它的 Deployment）
func workloadsOf(snap *cluster.ClusterSnapshot, namespace, service string) []string {
	rsOwner := map[string]string{}
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.Namespace == namespace && rs.OwnerKind == "Deployment" {
			rsOwner[rs.Name] = rs.OwnerName
		}
	}
	seen := map[string]bool{}
	var keys []string
	for _, p := range snap.ServicePods(namespace, service) {
		kind, name := p.Summary.OwnerKind, p.Summary.OwnerName
		if kind == "ReplicaSet" {
			kind, name = "Deployment", rsOwner[name]
		}
		if name == "" || (kind != "Deployment" && kind != "StatefulSet" && kind != "DaemonSet") {
			continue
		}
		key := namespace + "/" + strings.ToLower(kind) + "/" + name
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// commitsOf 只留说明的第一行、提交号前 7 位；oldestFirst 时倒成新的在前
func commitsOf(in []github.Commit, oldestFirst bool) []model.CodeCommit {
	out := make([]model.CodeCommit, 0, len(in))
	for _, c := range in {
		sha := c.SHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		title, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, model.CodeCommit{SHA: sha, Title: strings.TrimSpace(title), Author: c.Author, At: stamp(c.Date), URL: c.URL})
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
