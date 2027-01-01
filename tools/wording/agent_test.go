// Package wording 只有测试：主控与 Station 的程序写出来的话（通知、给模型的提示词与工具说明、接口的说明、日志）里，
// 「Agent」只能说每台节点上只采本机数据的那个；集群里上报、读 K8s、执行操作的叫 Station。
//
// v3 里集群的那一个叫 Agent，v4 改了名。页面文案的同一条规则在 atlhyper_web/src/i18n/agent-wording.test.ts。
package wording

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const repoRoot = "../.."

var (
	agentWord = regexp.MustCompile(`\bAgents?\b`)
	// 说的不是我们的 Agent（HTTP 头、别人的产品名），与说旧版的固定写法（连着这一版主控的可能是任意一种）
	settled = regexp.MustCompile(`User-Agent|Java Agent|Station 或 v3 的 Agent|Station or v3 Agent|Station または v3 の Agent`)
	scanned = []string{"atlhyper_master", "atlhyper_station", "cmd/atlhyper_station", "cmd/atlhyper_master"}
)

// perNode 说的确实是每台节点上那个 Agent 的（或是不给人看的名字）：哪个文件的哪一句、说的是谁。
// 新写一句带「Agent」的先想清楚说的是谁
var perNode = map[string]string{
	`atlhyper_master/investigate/investigation/casefile/objectstate/resource_programs.go: 这台的 Agent 还不会报，要更新`:                                                                                                                                                                                                            "节点上的那个",
	`atlhyper_master/investigate/ai/tools/programs.go: state 不是 ok 时说不出是谁，⛔ 不当成没有程序在用：off 是这台关着、没有去读，agent_old 是这台的 Agent 要更新，no_data 是这段时间什么都没有报。notCounted 是这台的系统不按程序记的几样。`:                                                                                                                                            "节点上或外面的机器上的那个",
	`atlhyper_master/shared/wording/node_agent.go: 监控断了 {time}：这台的 CPU、内存、磁盘和上面的容器日志现在看不到，坏了也不会提醒。上面的应用照常，请求、链路照常看得到。先看这台上 Agent 的 Pod`:                                                                                                                                                                                  "每台节点上的那个",
	`atlhyper_master/shared/wording/node_agent.go: 断了 {time}：每一台的 CPU、内存、磁盘和容器日志现在都看不到，坏了也不会提醒。应用照常，请求、链路照常看得到。多半是 Agent 连不到 Station：先看 Agent 的 Pod 日志`:                                                                                                                                                                  "每台节点上的那个",
	`atlhyper_master/shared/wording/node_agent.go: 監視が途絶えてから {time}：このノードの CPU・メモリ・ディスクとコンテナログが見えず、悪化しても通知されません。上のアプリには影響がなく、リクエストとトレースは通常どおり見られます。まずこのノードの Agent の Pod を確認してください`:                                                                                                                                       "每台节点上的那个",
	`atlhyper_master/shared/wording/node_agent.go: 途絶えてから {time}：全ノードの CPU・メモリ・ディスクとコンテナログが見えず、悪化しても通知されません。アプリには影響がなく、リクエストとトレースは通常どおり見られます。Agent が Station に接続できていない可能性が高いため、まず Agent の Pod のログを確認してください`:                                                                                                              "每台节点上的那个",
	`atlhyper_master/shared/wording/node_agent.go: monitoring lost for {time}: its CPU, memory, disks and container logs can’t be seen, and you won’t be told if they get worse. Apps on it are not affected; requests and traces still show. Check the Agent Pod on this node first`:                                    "每台节点上的那个",
	`atlhyper_master/shared/wording/node_agent.go: lost for {time}: CPU, memory, disks and container logs of every node can’t be seen, and you won’t be told if they get worse. Apps are not affected; requests and traces still show. Most likely the Agents can’t reach the Station: check the Agent Pods’ logs first`: "每台节点上的那个",
	`atlhyper_station/agent.go: Agent`: "日志的模块名，不是话",
	`atlhyper_station/repository/ch/query/check/metrics_contract.go: [契约自检] 各台节点上装了 Agent，却一次节点指标都没有收到，多半是它们送不到这里`:                                                                    "每台节点上的那个",
	`atlhyper_station/repository/ch/query/check/metrics_contract.go: 看各台节点上的 Agent 在不在、日志里哪一项没有读成；用的是你自己的 node-exporter 时，看它开了哪几项`:                                                    "每台节点上那个",
	`atlhyper_station/repository/ch/query/check/metrics_contract.go: 看任意一台节点上 Agent 的日志：地址写错、集群里的名字解析不了、网络策略没放行收数据的端口（4318）`:                                                          "每台节点上的那个",
	`atlhyper_station/repository/ch/query/check/kubelet_contract.go: 由每台节点上的 Agent 采，看它的采集器日志里 kubeletstats 与 prometheus/kubelet_volumes 的报错，和它的账号有没有 nodes/stats、nodes/metrics 的读权限`: "每台节点上的那个",
}

func TestAgentMeansTheOneOnEveryNode(t *testing.T) {
	seen := map[string]bool{}
	for _, dir := range scanned {
		root := filepath.Join(repoRoot, dir)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				text, err := strconv.Unquote(lit.Value)
				if err != nil || !agentWord.MatchString(settled.ReplaceAllString(text, "")) {
					return true
				}
				key := filepath.ToSlash(rel) + ": " + text
				if seen[key] = true; perNode[key] == "" {
					t.Errorf("%s:%d 说到了 Agent：上报、执行指令、读 K8s 的那个叫 Station；说的确实是每台节点上那个的，在 perNode 里登记。\n%s", rel, fset.Position(lit.Pos()).Line, text)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for key := range perNode {
		if !seen[key] {
			t.Errorf("登记了、代码里已经没有的：%s", key)
		}
	}
}

// 对照：说错的认得出来，固定写法与别人的名字不算
func TestAgentWordRecognized(t *testing.T) {
	for text, want := range map[string]bool{
		"等 Agent 超时":           true,
		"The Agent is offline": true,
		"这个集群的 Station 或 v3 的 Agent 版本较旧": false,
		"User-Agent":    false,
		"agent_offline": false,
	} {
		if got := agentWord.MatchString(settled.ReplaceAllString(text, "")); got != want {
			t.Errorf("%q → %v", text, got)
		}
	}
	if !slices.Contains(scanned, "atlhyper_master") {
		t.Error("主控的话要查")
	}
}
