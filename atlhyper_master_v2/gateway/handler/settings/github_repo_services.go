package settings

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/atlhyper_master_v2/model"
)

// repoView 仓库列表的一行：授权信息 + 对应的服务 + 最近一次提交
type repoView struct {
	github.AuthorizedRepo
	Services         []repoServiceRef `json:"services"`
	LastCommit       *repoLastCommit  `json:"lastCommit,omitempty"`
	LastCommitStatus string           `json:"lastCommitStatus"` // ok / unavailable（GitHub 没返回，比如限流）
}

// repoLastCommit 列表里的最近一次提交：说明只给标题行（与列提交的工具同一条截短规则），正文可能长达几万字
type repoLastCommit struct {
	SHA    string    `json:"sha"`
	Title  string    `json:"title"`
	Author string    `json:"author"`
	Date   time.Time `json:"date"`
}

func repoLastCommitOf(c github.Commit) *repoLastCommit {
	title, _ := c.ShortTitle()
	return &repoLastCommit{SHA: c.SHA, Title: title, Author: c.Author, Date: c.Date}
}

type repoServiceRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Environment 只对这个环境的服务（空串 = 只对没报环境的）；不带 = 各环境都算（加环境之前的登记都是这样）
	Environment *string `json:"environment,omitempty"`
}

// key 去重用：同一个命名空间、服务、环境（不带与空串是两种登记）
func (r repoServiceRef) key() [4]string {
	env, all := "", "all"
	if r.Environment != nil {
		env, all = *r.Environment, ""
	}
	return [4]string{r.Namespace, r.Name, env, all}
}

const (
	lastCommitOK          = "ok"
	lastCommitUnavailable = "unavailable"

	// 取最近提交：每个仓库一次请求，并发上限与总时限都小，仓库多时不拖慢整个列表
	lastCommitConcurrency = 4
	lastCommitTimeout     = 5 * time.Second

	maxServicesPerRepo  = 50
	maxRepoServicesBody = 16 << 10
	// maxRepoServiceEnvLen 环境名的上限（与告警条件、Agent 指令的环境上限一致）
	maxRepoServiceEnvLen = 128
)

// lastCommits 并发取每个仓库默认分支的最近一次提交；取不到的不在结果里
func (h *GitHubHandler) lastCommits(ctx context.Context, repos []github.Repository) map[string]github.Commit {
	ctx, cancel := context.WithTimeout(ctx, lastCommitTimeout)
	defer cancel()

	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out = make(map[string]github.Commit, len(repos))
		sem = make(chan struct{}, lastCommitConcurrency)
	)
	for _, repo := range repos {
		wg.Add(1)
		go func(repo github.Repository) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			commits, err := h.ghClient.ListCommits(ctx, repo.FullName, repo.DefaultBranch, 1)
			if err != nil {
				githubLog.Warn("取最近一次提交失败", "repo", repo.FullName, "err", err)
				return
			}
			if len(commits) == 0 {
				return
			}
			mu.Lock()
			out[repo.FullName] = commits[0]
			mu.Unlock()
		}(repo)
	}
	wg.Wait()
	return out
}

var (
	// GitHub 的账号名与仓库名：字母、数字、短横线、下划线、点
	githubNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	// K8s 的命名空间与 Service 名（DNS-1123 label）
	dnsLabelPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
)

type setRepoServicesRequest struct {
	Services *[]repoServiceRef `json:"services"`
}

// SetRepoServices PUT /api/github/repos/{owner}/{repo}/services — 把一个仓库对应的服务整组换掉
func (h *GitHubHandler) SetRepoServices(w http.ResponseWriter, r *http.Request) {
	owner, name := r.PathValue("owner"), r.PathValue("repo")
	if !githubNamePattern.MatchString(owner) || !githubNamePattern.MatchString(name) {
		handler.WriteError(w, http.StatusBadRequest, "仓库名不合法")
		return
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRepoServicesBody))
	dec.DisallowUnknownFields()
	var req setRepoServicesRequest
	if err := dec.Decode(&req); err != nil || req.Services == nil {
		handler.WriteError(w, http.StatusBadRequest, "请求体要是 {\"services\": [{\"namespace\", \"name\", \"environment\"（可不带）}]}")
		return
	}
	if len(*req.Services) > maxServicesPerRepo {
		handler.WriteError(w, http.StatusBadRequest, "一个仓库最多对应 50 个服务")
		return
	}

	seen := make(map[[4]string]bool)
	services := make([]database.RepoService, 0, len(*req.Services))
	refs := make([]repoServiceRef, 0, len(*req.Services))
	for _, s := range *req.Services {
		if !dnsLabelPattern.MatchString(s.Namespace) || !dnsLabelPattern.MatchString(s.Name) {
			handler.WriteError(w, http.StatusBadRequest, "命名空间和服务名要是小写字母、数字和短横线")
			return
		}
		if s.Environment != nil && len(*s.Environment) > maxRepoServiceEnvLen {
			handler.WriteError(w, http.StatusBadRequest, "环境名太长")
			return
		}
		if seen[s.key()] {
			continue
		}
		seen[s.key()] = true
		services = append(services, database.RepoService{Namespace: s.Namespace, Service: s.Name, Env: s.Environment})
		refs = append(refs, s)
	}

	if ok := h.repoAuthorized(w, r, owner+"/"+name); !ok {
		return
	}
	if err := h.opsSvc.ReplaceRepoServices(r.Context(), owner+"/"+name, services); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "保存失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{"services": refs})
}

// repoAuthorized 仓库在 GitHub 连接的授权范围内（与设置页列出的是同一份）；不在或还没连上时已写出 404
// （范围外的登记在页面上看不到、也删不掉）
func (h *GitHubHandler) repoAuthorized(w http.ResponseWriter, r *http.Request, fullName string) bool {
	inst, err := h.querySvc.GetGitHubInstallation(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "读取 GitHub 连接失败", err)
		return false
	}
	if inst == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "还没有连上 GitHub")
		return false
	}
	repos, err := h.ghClient.ListRepos(r.Context(), inst.InstallationID)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "暂时取不到 GitHub 的仓库列表")
		return false
	}
	for _, repo := range repos {
		if strings.EqualFold(repo.FullName, fullName) {
			return true
		}
	}
	handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个仓库不在 GitHub 连接的授权范围内")
	return false
}

// ServiceOptions GET /api/github/service-options?cluster_id= — 登记服务时的选项：这个集群链路里的服务（命名空间、名字），
// 有两个以上环境的带上环境选项（只有一个环境时为空数组，页面不出现环境选择；不选 = 各环境都算）。与告警条件「看哪个服务」同一处
func (h *GitHubHandler) ServiceOptions(w http.ResponseWriter, r *http.Request) {
	clusterID := handler.ClusterIDFromQuery(r)
	if clusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
		return
	}
	options := []model.ConditionServiceOption{}
	if h.snaps != nil {
		snap, err := h.snaps.GetSnapshot(r.Context(), clusterID)
		if err != nil {
			handler.WriteInternalError(w, "读取集群快照失败", err)
			return
		}
		options = model.ServiceOptionsOf(snap)
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"data": options})
}
