package settings

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/github"
)

// 仓库列表与最近提交；某个仓库取提交失败时只影响它自己
type fakeRepoReader struct {
	fakeGitHub
	repos   []github.Repository
	commits map[string]github.Commit // 不在表里 = 取提交失败
}

func (f *fakeRepoReader) ListRepos(context.Context, int64) ([]github.Repository, error) {
	return f.repos, nil
}
func (f *fakeRepoReader) ListCommits(_ context.Context, repo, _ string, _ int) ([]github.Commit, error) {
	if c, ok := f.commits[repo]; ok {
		return []github.Commit{c}, nil
	}
	return nil, errors.New("rate limited")
}

type fakeRepoServiceStore struct {
	fakeGitHubStore
	services []database.RepoService
	replaced map[string][]database.RepoService
}

func (s *fakeRepoServiceStore) ListRepoServices(context.Context) ([]database.RepoService, error) {
	return s.services, nil
}
func (s *fakeRepoServiceStore) ReplaceRepoServices(_ context.Context, repo string, services []database.RepoService) error {
	if s.replaced == nil {
		s.replaced = map[string][]database.RepoService{}
	}
	s.replaced[repo] = services
	return nil
}

func TestRepos_IncludesServicesAndLastCommit(t *testing.T) {
	gh := &fakeRepoReader{
		repos: []github.Repository{{FullName: "example-org/shop", DefaultBranch: "main"}, {FullName: "example-org/platform", DefaultBranch: "main"}},
		commits: map[string]github.Commit{
			"example-org/shop": {SHA: "abc123", Message: "修复购物车数量上限\n\n" + strings.Repeat("正文", 20000), Author: "dev", AvatarURL: "https://example.com/a.png",
				Date: time.Date(2026, 11, 28, 6, 40, 0, 0, time.UTC)},
		},
	}
	store := &fakeRepoServiceStore{
		fakeGitHubStore: fakeGitHubStore{saved: &database.GitHubInstallation{InstallationID: 7}},
		services:        []database.RepoService{{Repo: "example-org/shop", Namespace: "shop", Service: "checkout"}},
	}
	rec := httptest.NewRecorder()
	NewGitHubHandler(gh, store, store).Repos(rec, httptest.NewRequest(http.MethodGet, "/api/github/repos", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/github/repos", http.StatusOK, rec.Body.Bytes())

	var body struct {
		Data []struct {
			FullName         string              `json:"fullName"`
			Services         []map[string]string `json:"services"`
			LastCommit       map[string]any      `json:"lastCommit"`
			LastCommitStatus string              `json:"lastCommitStatus"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	shop, platform := body.Data[0], body.Data[1]
	if len(shop.Services) != 1 || shop.Services[0]["name"] != "checkout" || shop.LastCommit == nil || shop.LastCommitStatus != "ok" {
		t.Errorf("shop = %+v", shop)
	}
	// 最近一次提交只给标题行（页面直接显示），不给整条说明与头像
	if shop.LastCommit["title"] != "修复购物车数量上限" || shop.LastCommit["sha"] != "abc123" || shop.LastCommit["author"] != "dev" {
		t.Errorf("lastCommit: title=%v sha=%v author=%v", shop.LastCommit["title"], shop.LastCommit["sha"], shop.LastCommit["author"])
	}
	if _, ok := shop.LastCommit["message"]; ok {
		t.Error("lastCommit 不该带整条说明")
	}
	if n := rec.Body.Len(); n > 2000 {
		t.Errorf("响应 %d 个字节：说明正文不该进响应", n)
	}
	if len(platform.Services) != 0 || platform.LastCommit != nil || platform.LastCommitStatus != "unavailable" {
		t.Errorf("platform = %+v", platform)
	}
}

func putServices(h *GitHubHandler, owner, repo, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/github/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/services", strings.NewReader(body))
	req.SetPathValue("owner", owner)
	req.SetPathValue("repo", repo)
	rec := httptest.NewRecorder()
	h.SetRepoServices(rec, req)
	return rec
}

func TestSetRepoServices(t *testing.T) {
	cases := []struct {
		name, owner, repo, body string
		status                  int
		want                    []database.RepoService
	}{
		{"正常，重复的合并", "example-org", "shop", `{"services":[{"namespace":"shop","name":"checkout"},{"namespace":"shop","name":"checkout"},{"namespace":"shop","name":"catalog"}]}`, 200,
			[]database.RepoService{{Namespace: "shop", Service: "checkout"}, {Namespace: "shop", Service: "catalog"}}},
		{"清空", "example-org", "shop", `{"services":[]}`, 200, []database.RepoService{}},
		{"按环境登记：不带、空串、dev 是三种，重复的合并", "example-org", "shop",
			`{"services":[{"namespace":"shop","name":"checkout"},{"namespace":"shop","name":"checkout","environment":""},{"namespace":"shop","name":"checkout","environment":"dev"},{"namespace":"shop","name":"checkout","environment":"dev"}]}`, 200,
			[]database.RepoService{{Namespace: "shop", Service: "checkout"}, {Namespace: "shop", Service: "checkout", Env: strPtr("")}, {Namespace: "shop", Service: "checkout", Env: strPtr("dev")}}},
		{"环境名太长", "example-org", "shop", `{"services":[{"namespace":"shop","name":"checkout","environment":"` + strings.Repeat("x", 129) + `"}]}`, 400, nil},
		{"服务名不合法", "example-org", "shop", `{"services":[{"namespace":"shop","name":"Check Out"}]}`, 400, nil},
		{"仓库名不合法", "example-org", "sh%op", `{"services":[]}`, 400, nil},
		{"多余的字段", "example-org", "shop", `{"services":[],"extra":1}`, 400, nil},
		{"缺 services", "example-org", "shop", `{}`, 400, nil},
		{"不在授权范围内", "example-org", "other", `{"services":[]}`, 404, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := &fakeRepoServiceStore{fakeGitHubStore: fakeGitHubStore{saved: &database.GitHubInstallation{InstallationID: 7}}}
			gh := &fakeRepoReader{repos: []github.Repository{{FullName: "example-org/shop"}}}
			rec := putServices(NewGitHubHandler(gh, store, store), c.owner, c.repo, c.body)
			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, c.status, rec.Body)
			}
			if c.status != 200 {
				if len(store.replaced) != 0 {
					t.Error("参数不合法时不应写入")
				}
				return
			}
			got := store.replaced[c.owner+"/"+c.repo]
			if len(got) != len(c.want) {
				t.Fatalf("写入 %+v, want %+v", got, c.want)
			}
			for i := range got {
				if got[i].Namespace != c.want[i].Namespace || got[i].Service != c.want[i].Service || (got[i].Env == nil) != (c.want[i].Env == nil) ||
					got[i].Env != nil && *got[i].Env != *c.want[i].Env {
					t.Errorf("写入 %+v, want %+v", got, c.want)
				}
			}
			contract.AssertValid(t, http.MethodPut, "/api/github/repos/{owner}/{repo}/services", http.StatusOK, rec.Body.Bytes())
		})
	}
}

// 还没连上 GitHub：什么都不写
func TestSetRepoServices_NotConnected(t *testing.T) {
	store := &fakeRepoServiceStore{}
	rec := putServices(NewGitHubHandler(&fakeRepoReader{}, store, store), "example-org", "shop", `{"services":[]}`)
	if rec.Code != http.StatusNotFound || len(store.replaced) != 0 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, store.replaced)
	}
}

func strPtr(s string) *string { return &s }
