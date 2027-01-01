package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/redact"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// 公认的凭据类文件名（按文件名认，不看路径的目录部分、不分大小写）；反例原样当代码读
func TestIsCredentialFile(t *testing.T) {
	cases := map[string]bool{
		".env": true, "deploy/.env": true, "config/.env.production": true, ".env.local": true, ".env.example": true,
		"certs/server.pem": true, "tls.key": true, "client.p12": true, "store.pfx": true,
		"infra/prod.tfvars": true, "terraform.tfstate": true, "home/.ssh/id_rsa": true, "id_ed25519": true,
		"admin.kubeconfig": true, "credentials.json": true, "gcp/Credentials.JSON": true, "CERT.PEM": true,
		"infra.env": true, "local/ubuntu/env/app.env": true, "Prod.ENV": true,

		"main.go": false, "README.md": false, "env.go": false, ".envrc": false, "id_rsa.pub": false, "keys.go": false,
		"credentials.go": false, "tfvars.md": false, "Dockerfile": false, "deploy/key.yaml": false, "kubeconfig.go": false,
		"docs/.env.md/readme": false, "": false, "env.md": false, "environment.go": false, "envs/README.md": false,
	}
	for path, want := range cases {
		if got := redact.IsCredentialFile(path); got != want {
			t.Errorf("%q：%v，应为 %v", path, got, want)
		}
	}
}

// fakeFileGitHub 记下读了哪些文件
type fakeFileGitHub struct {
	codehost.CodeHost
	reads []string
}

func (f *fakeFileGitHub) ReadFile(_ context.Context, _, path, _ string) (*codehost.File, error) {
	f.reads = append(f.reads, path)
	return &codehost.File{Path: path, Content: "package main // " + path}, nil
}

func (f *fakeFileGitHub) SearchCode(context.Context, string, string) ([]codehost.CodeSearchResult, error) {
	return []codehost.CodeSearchResult{{Path: "deploy/.env"}, {Path: "cmd/main.go"}}, nil
}

// ResolveCommit 按仓库读不给提交时解析默认分支的最新提交
func (f *fakeFileGitHub) ResolveCommit(context.Context, string, string) (string, error) {
	return "0123456789abcdef0123456789abcdef01234567", nil
}

func (f *fakeFileGitHub) IsPrivateRepo(context.Context, string) (bool, error) { return false, nil }

func githubBase(t *testing.T, gh *fakeFileGitHub) (toolbase.Base, *auditRows) {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(codeTools(gh, NewGitHubRepoScope(gh, nil), nil)...)
	audit := &auditRows{}
	b, err := toolbase.NewToolBase(reg, audit, toolbase.Options{ContentRetention: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return b, audit
}

// 凭据类文件整份不给（按凭据档被通道上限拦下，四个通道一样）：没读、回「不交给 AI」与替代办法、审计有失败行；
// 阳性对照：同一个仓库的代码文件照常读到
func TestReadCredentialFileWithheld(t *testing.T) {
	for _, caller := range everyChannel() {
		gh := &fakeFileGitHub{}
		b, audit := githubBase(t, gh)
		_, err := b.Invoke(context.Background(), caller, toolbase.Call{Name: "code_read_file", Params: `{"repo":"owner/repo","path":"deploy/.env"}`})
		var held *toolbase.WithheldError
		if !errors.As(err, &held) || held.Reason != toolbase.WithheldCeiling || held.Label != toolkit.LabelCredentialFile {
			t.Fatalf("%s：应不交给 AI：%v", caller.Channel, err)
		}
		if !strings.Contains(err.Error(), "凭据类文件") || held.Instead == "" {
			t.Errorf("%s：交给模型的话：%v", caller.Channel, err)
		}
		if len(gh.reads) != 0 {
			t.Errorf("%s：凭据类文件被读了：%v", caller.Channel, gh.reads)
		}
		if len(audit.rows) != 1 || audit.rows[0].Success || audit.rows[0].ErrorMessage != toolbase.CodeWithheld {
			t.Errorf("%s：审计：%+v", caller.Channel, audit.rows)
		}
		res, err := b.Invoke(context.Background(), caller, toolbase.Call{Name: "code_read_file", Params: `{"repo":"owner/repo","path":"cmd/main.go"}`})
		if err != nil || !strings.Contains(res.ForModel, "cmd/main.go") || len(gh.reads) != 1 {
			t.Fatalf("%s：阳性对照：代码文件要读到：%v %v", caller.Channel, err, gh.reads)
		}
	}
}

// 搜代码的结果照常列出凭据类文件的路径（知道它在，读不到内容）
func TestSearchListsCredentialFilePaths(t *testing.T) {
	b, _ := githubBase(t, &fakeFileGitHub{})
	res, err := b.Invoke(context.Background(), everyChannel()[0], toolbase.Call{Name: "github_search_code", Params: `{"repo":"owner/repo","query":"DB_HOST"}`})
	if err != nil || !strings.Contains(res.ForModel, "deploy/.env") {
		t.Errorf("%v %+v", err, res)
	}
}

// 工具说明写明拿不到哪些文件（名单从代码里的那一份渲染）与占位的写法
func TestReadFileDescriptionNamesCredentialFiles(t *testing.T) {
	b, _ := githubBase(t, &fakeFileGitHub{})
	var desc string
	for _, d := range b.Definitions(everyChannel()[0]) {
		if d.Name == "code_read_file" {
			desc = d.Description
		}
	}
	if desc == "" {
		t.Fatal("清单里没有 code_read_file")
	}
	for _, p := range redact.CredentialFilePatterns() {
		if !strings.Contains(desc, p) {
			t.Errorf("说明里没有 %s：%s", p, desc)
		}
	}
	for _, want := range []string{"这里拿不到（不交给 AI）：凭据类文件", "<REDACTED:…>"} {
		if !strings.Contains(desc, want) {
			t.Errorf("说明里没有「%s」：%s", want, desc)
		}
	}
}
