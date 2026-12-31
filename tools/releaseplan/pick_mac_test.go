package releaseplan

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const macAgent = "atlhyper-agent-darwin-arm64"

// macShelf 一个小仓，加上 GitHub 那边留着的几份：编它们的提交、哪个仓跑的、校验和
type macShelf struct {
	t         *testing.T
	repo, bin string
	artifacts []string // gh 答的几行 JSON
}

func newMacShelf(t *testing.T) *macShelf {
	s := &macShelf{t: t, repo: t.TempDir(), bin: t.TempDir()}
	s.git("init", "-q", "-b", "dev")
	s.write("go.mod", "module AtlHyper\n\ngo 1.26\n")
	s.write("main.go", "package main\n\nvar version, built string\n\nfunc main() { println(version, built) }\n")
	s.commit("第一个")
	return s
}

func (s *macShelf) git(args ...string) string {
	s.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = s.repo
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v：%v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (s *macShelf) write(file, content string) {
	s.t.Helper()
	file = filepath.Join(s.repo, file)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// commit 都提交上去；时刻一个比一个晚
func (s *macShelf) commit(message string) string {
	s.t.Helper()
	n := len(strings.Fields(s.git("rev-list", "--all")))
	s.t.Setenv("GIT_COMMITTER_DATE", fmt.Sprintf("2026-12-31T00:%02d:00Z", n))
	s.git("add", "-A")
	s.git("commit", "-q", "-m", message)
	return s.git("rev-parse", "HEAD")
}

// build 用现在这个仓编一份给 Mac 的，压缩好
func (s *macShelf) build(commit string) []byte {
	s.t.Helper()
	out := filepath.Join(s.t.TempDir(), "program")
	cmd := exec.Command("go", "build", "-buildvcs=true", "-ldflags=-X AtlHyper/common/buildinfo.version=mac-"+commit[:7]+" -X AtlHyper/common/buildinfo.built=1", "-o", out, ".")
	cmd.Dir = s.repo
	cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0")
	if said, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("%v %s", err, said)
	}
	program, err := os.ReadFile(out)
	if err != nil {
		s.t.Fatal(err)
	}
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	_, _ = z.Write(program)
	_ = z.Close()
	return packed.Bytes()
}

// keep GitHub 那边多留一份；change 可以改它记着的
func (s *macShelf) keep(commit string, packed []byte, change func(line string) string) {
	s.t.Helper()
	var file bytes.Buffer
	z := zip.NewWriter(&file)
	w, err := z.Create(macAgent + ".gz")
	if err != nil {
		s.t.Fatal(err)
	}
	_, _ = w.Write(packed)
	_ = z.Close()
	id := len(s.artifacts) + 1
	if err := os.WriteFile(filepath.Join(s.bin, fmt.Sprintf("%d.zip", id)), file.Bytes(), 0o644); err != nil {
		s.t.Fatal(err)
	}
	sum := sha256.Sum256(file.Bytes())
	line := fmt.Sprintf(`{"id":%d,"expired":false,"digest":"sha256:%s","workflow_run":{"repository_id":1,"head_repository_id":1,"head_sha":"%s"}}`, id, hex.EncodeToString(sum[:]), commit)
	if change != nil {
		line = change(line)
	}
	s.artifacts = append(s.artifacts, line)
}

// pick 跑一遍挑的那个脚本；gh 换成假的，照样用真的 jq 筛
func (s *macShelf) pick(down bool) (said, outputs string) {
	s.t.Helper()
	list := filepath.Join(s.bin, "list.json")
	if err := os.WriteFile(list, []byte(`{"artifacts":[`+strings.Join(s.artifacts, ",")+`]}`), 0o644); err != nil {
		s.t.Fatal(err)
	}
	gh := `#!/bin/sh
` + map[bool]string{true: "exit 1", false: ""}[down] + `
for one; do case $one in */zip) id=${one%/zip}; exec cat ` + s.bin + `/${id##*/}.zip ;; esac; last=$one; done
exec jq -r "$last" ` + list + `
`
	if err := os.WriteFile(filepath.Join(s.bin, "gh"), []byte(gh), 0o755); err != nil {
		s.t.Fatal(err)
	}
	script, err := filepath.Abs("../agentrelease/pick-mac.sh")
	if err != nil {
		s.t.Fatal(err)
	}
	dir, output := filepath.Join(s.t.TempDir(), "taken"), filepath.Join(s.t.TempDir(), "output")
	if err := os.WriteFile(output, nil, 0o644); err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.Command("bash", script, dir)
	cmd.Dir = s.repo
	cmd.Env = append(os.Environ(), "PATH="+s.bin+":"+os.Getenv("PATH"), "GITHUB_REPOSITORY=o/r", "GITHUB_REF_NAME=dev", "GITHUB_OUTPUT="+output, "WAIT_EVERY=0", "GITHUB_STEP_SUMMARY=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("挑不到也不算出错：%v\n%s", err, out)
	}
	raw, _ := os.ReadFile(output)
	if commit := regexp.MustCompile(`(?m)^commit=`).Match(raw); commit {
		packed, err := os.ReadFile(filepath.Join(dir, macAgent+".gz"))
		sum := sha256.Sum256(packed)
		if err != nil || !strings.Contains(string(raw), "sha256="+hex.EncodeToString(sum[:])+"\n") {
			s.t.Errorf("放好的与说的校验和对不上：%v %s", err, raw)
		}
	}
	return string(out), string(raw)
}

// 挑哪一份：Agent 没有改过就一直是最早的那一份，改过之后没有新的就带旧的、说清楚
func TestPickMac_WhichOne(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("没有 jq") // 流水线的机器上有
	}
	s := newMacShelf(t)
	first := s.git("rev-parse", "HEAD")
	if said, outputs := s.pick(false); outputs != "" || !strings.Contains(said, "::warning title=这个主控没有带 Mac 用的程序::") {
		t.Errorf("一份都没有：%s %s", outputs, said)
	}
	s.keep(first, s.build(first), nil)
	s.write("atlhyper_web/a.ts", "x")
	s.write("common/a_test.go", "package common\n")
	second := s.commit("没有动 Agent")
	s.keep(second, s.build(second), nil)
	said, outputs := s.pick(false)
	if !strings.Contains(outputs, "commit="+first+"\n") || !strings.Contains(said, "::notice title=Mac 用的程序::mac-"+first[:7]+"，") {
		t.Errorf("没有改过 Agent，要的是最早的那一份 %s：%s %s", first, outputs, said)
	}

	s.write("common/a.go", "package common\n")
	third := s.commit("动了 Agent")
	if said, outputs = s.pick(false); !strings.Contains(outputs, "commit="+first+"\n") || !strings.Contains(said, "::warning title=Mac 用的程序是旧的一版::mac-"+first[:7]+"，之后 Agent 的代码又有 1 个提交") {
		t.Errorf("还没有新的，带旧的、说清楚：%s %s", outputs, said)
	}
	s.keep(third, s.build(third), nil)
	if said, outputs = s.pick(false); !strings.Contains(outputs, "commit="+third+"\n") || !strings.Contains(said, "::notice ") {
		t.Errorf("有新的了：%s %s", outputs, said)
	}
	if said, outputs = s.pick(true); outputs != "" || !strings.Contains(said, "::warning title=这个主控没有带 Mac 用的程序::问不到") {
		t.Errorf("GitHub 答不上来：%s %s", outputs, said)
	}
}

// 不是自己的流水线编的、对不上的，都不要：看下一份
func TestPickMac_OnlyOurOwn(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("没有 jq")
	}
	s := newMacShelf(t)
	good := s.git("rev-parse", "HEAD")
	packed := s.build(good)
	s.write("common/c.go", "package common\n")
	last := s.commit("又改了")
	lastPacked := s.build(last)
	s.write("common/c.go", "package common // 没有提交的改动\n")
	dirty := s.build(last)
	s.git("checkout", "-q", ".")
	s.git("checkout", "-q", "-b", "other") // 比这次发布的还新，但还没有合进来
	s.write("common/b.go", "package common\n")
	elsewhere := s.commit("别处的")
	fromElsewhere := s.build(elsewhere)
	s.git("checkout", "-q", "dev")

	s.keep(good, packed, nil)
	for name, tc := range map[string]struct {
		commit string
		packed []byte
		change func(string) string
	}{
		"别人的副本跑出来的": {last, lastPacked, func(l string) string {
			return strings.Replace(l, `"head_repository_id":1`, `"head_repository_id":2`, 1)
		}},
		"过期了的":          {last, lastPacked, func(l string) string { return strings.Replace(l, `"expired":false`, `"expired":true`, 1) }},
		"提交不在这次的代码里":    {elsewhere, fromElsewhere, nil},
		"校验和对不上":        {last, lastPacked, func(l string) string { return regexp.MustCompile(`sha256:\w`).ReplaceAllString(l, "sha256:g") }},
		"程序说自己是别的提交编的":  {last, packed, nil},
		"编的时候有没提交的改动":   {last, dirty, nil},
		"里面不是我们的程序，是别的": {last, []byte("not a program"), nil},
	} {
		s.artifacts = s.artifacts[:1]
		s.keep(tc.commit, tc.packed, tc.change)
		if said, outputs := s.pick(false); !strings.Contains(outputs, "commit="+good+"\n") {
			t.Errorf("%s：挑了 %q\n%s", name, outputs, said)
		}
	}
	s.artifacts = s.artifacts[:1]
	s.keep(last, lastPacked, nil) // 对照：都对的那一份挑得到
	if _, outputs := s.pick(false); !strings.Contains(outputs, "commit="+last+"\n") {
		t.Errorf("都对的那一份也没有挑：%q", outputs)
	}
}

// 哪些改了算改过 Agent：在 Mac 上编它用到的目录一个都不少
func TestPickMac_PathsCoverTheAgent(t *testing.T) {
	b, err := os.ReadFile("../agentrelease/pick-mac.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^paths=\((.*)\)$`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("没有找到 paths")
	}
	paths := strings.Fields(m[1])
	list := exec.Command("go", "list", "-deps", "-tags", "remove_all_sd", "./cmd/atlhyper_agent")
	list.Dir = "../.."
	list.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=1")
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	needed := 0
	for line := range strings.Lines(string(out)) {
		path, own := strings.CutPrefix(strings.TrimSpace(line), "AtlHyper/")
		if !own {
			continue
		}
		needed++
		if !slices.ContainsFunc(paths, func(p string) bool { return path == p || strings.HasPrefix(path, p+"/") }) {
			t.Errorf("它用到 %s，改了它不算改过 Agent", path)
		}
	}
	if needed < 10 || !slices.Contains(paths, "go.mod") || !slices.Contains(paths, "go.sum") || !slices.Contains(paths, "tools/agentrelease/build-mac.sh") {
		t.Errorf("数到 %d 个包，%q", needed, paths)
	}
}

// 没有排到机器的说是没有机器；排到了、自己没过的不归它说
func TestMacQueue(t *testing.T) {
	for name, tc := range map[string]struct {
		jobs string
		ok   bool
	}{
		"没有排到":        {`{"name":"install on macOS","conclusion":"cancelled","runner_id":0}`, false},
		"被发布的流水线调用时":  {`{"name":"test / agent on macOS","conclusion":"cancelled","runner_id":0}`, false},
		"跑了，没过":       {`{"name":"install on macOS","conclusion":"failure","runner_id":7}`, true},
		"跑到时限被停掉":     {`{"name":"install on macOS","conclusion":"cancelled","runner_id":7}`, true},
		"别的任务没有排到":    {`{"name":"web types","conclusion":"cancelled","runner_id":0}`, true},
		"都过了，有一个没有要跑": {`{"name":"install on macOS","conclusion":"success","runner_id":7},{"name":"agent on macOS","conclusion":"skipped","runner_id":0}`, true},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(dir+"/gh", []byte("#!/bin/sh\nfor one; do last=$one; done\necho '{\"jobs\":["+tc.jobs+"]}' | jq -r \"$last\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "./mac_queue.sh", "agent on macOS", "install on macOS")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "GITHUB_REPOSITORY=o/r", "GITHUB_RUN_ID=1", "GITHUB_RUN_ATTEMPT=1")
		out, err := cmd.CombinedOutput()
		if (err == nil) != tc.ok || strings.Contains(string(out), "::error title=没有排到 Mac 机器::") == tc.ok {
			t.Errorf("%s：%v\n%s", name, err, out)
		}
	}
}
