package operations

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/agentquery/agentquerytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
	logmodel "AtlHyper/model/log"
)

func logCommand(p command.QueryLogsParams) *model.CreateCommandRequest {
	return &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryLogs, Source: command.SourceWeb, Params: p.ToParams()}
}

// 读日志正文（或按关键词数条数）而没写要哪一类日志的，不下发：新加的入口忘了按权限定，查不出东西，⛔ 不是悄悄把容器日志也给了。
// 只数条数的不用写
func TestCreateCommand_LogTextMustSayWhichKind(t *testing.T) {
	for _, c := range []struct {
		name string
		p    command.QueryLogsParams
		ok   bool
	}{
		{"列表没写", command.QueryLogsParams{Service: "checkout"}, false},
		{"按关键词数没写", command.QueryLogsParams{SubAction: command.LogsHistogram, Query: "timeout"}, false},
		{"列表写了只要应用日志", command.QueryLogsParams{Kind: command.LogKindApp}, true},
		{"列表写了两类都要", command.QueryLogsParams{Kind: command.LogKindAll}, true},
		{"只数条数", command.QueryLogsParams{SubAction: command.LogsHistogram, Level: "ERROR"}, true},
		{"按小时的条数", command.QueryLogsParams{SubAction: command.LogsHourStats}, true},
	} {
		bus := &mockProducer{}
		_, err := NewCommandService(bus, &mockCommandRepo{}, alwaysOnline{}).CreateCommand(context.Background(), logCommand(c.p))
		if c.ok != (err == nil) || c.ok != (bus.enqueuedCmd != nil) || !c.ok && !errors.Is(err, model.ErrInvalidCommand) {
			t.Errorf("%s：err = %v，下发了 = %v", c.name, err, bus.enqueuedCmd != nil)
		}
	}
}

// 旧版 Station 不认「只要应用日志」，照旧两类都给：列表在这里去掉容器那几条，按关键词数的减不出来、整个不给；
// 里面本来就没有容器日志的（v3 的 Agent 不收）照给
func TestExecuteCommandSync_StationIgnoresLogKind(t *testing.T) {
	ask := func(p command.QueryLogsParams, old bool) *command.Result {
		t.Helper()
		answer, err := (&agentquerytest.Station{Old: old}).ExecuteCommandSync(context.Background(), logCommand(p), 0)
		if err != nil {
			t.Fatal(err)
		}
		res, err := NewCommandService(&mockProducer{waitResult: answer}, &mockCommandRepo{}, alwaysOnline{}).ExecuteCommandSync(context.Background(), logCommand(p), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	list := command.QueryLogsParams{Kind: command.LogKindApp, Query: agentquerytest.Word}
	res := ask(list, true)
	var page logmodel.QueryResult
	if err := json.Unmarshal([]byte(res.Output), &page); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, agentquerytest.ContainerBody) || len(page.Logs) != 1 || page.Logs[0].Body != agentquerytest.AppBody || page.Total != 1 {
		t.Errorf("列表：%s", res.Output)
	}
	count := list
	count.SubAction = command.LogsHistogram
	if res := ask(count, true); res.Success || res.Output != "" || res.Code != command.CodeRejected {
		t.Errorf("按关键词数、里面混着容器日志：%+v", res)
	}
	count.Service = "checkout"
	if res := ask(count, true); !res.Success {
		t.Errorf("里面没有容器日志的照给：%+v", res)
	}
	// 对照：认得的 Station 与两类都要的，结果原样
	for name, p := range map[string]command.QueryLogsParams{"认得": list, "两类都要": {Kind: command.LogKindAll}} {
		old := name == "两类都要"
		want, _ := (&agentquerytest.Station{Old: old}).ExecuteCommandSync(context.Background(), logCommand(p), 0)
		if got := ask(p, old); got.Output != want.Output || !got.Success {
			t.Errorf("%s：结果应当原样：%s", name, got.Output)
		}
	}
}

// 守着「谁能读日志正文」只有一处说了算：下发日志查询的文件都登记在这里（写清要哪一类、凭什么），
// 「两类都要」只有 model.LogKindFor 能给。新加的读日志的入口要先想清楚没有 pod.logs.read 的人会不会看到容器日志
func TestLogQueries_OnlyFromRegisteredPlaces(t *testing.T) {
	const root = "../.."
	registered := map[string]string{
		"api/gateway/handler/observe/observe_logs.go": "列表与按关键词的柱图：按请求的人的权限（handler.LogKindOf）；柱图不带关键词时只数条数",
		"api/gateway/handler/observe/logs_page.go":    "日志列表的时间窗与翻页：只改要哪段时间，不下发、不定要哪一类（由 observe_logs.go 定）",
		"investigate/ai/tools/observe.go":             "AI 查日志：按调用者的权限（对话是本人，调查是看得到报告的那一级，MCP 是账号）",
		"investigate/ai/tools/cluster.go":             "AI 的结果按名单再收窄一次，不下发",
		"detect/errorgroups/query.go":                 "样例请求的日志：按链路编号，只要应用日志",
		"detect/errorgroups/detail.go":                "样例请求的日志：按链路编号，只要应用日志",
		"intake/chainsource/agent.go":                 "故障链证据：一个服务的日志，只要应用日志",
		"intake/hourstats/window.go":                  "认得出能由存下的小时合出来的柱图（只数条数）",
		"intake/hourstats/signals.go":                 "按小时的条数",
		"intake/hourstats/gather.go":                  "按小时的条数",
		"intake/hourstats/compose_logs.go":            "按小时的条数合成柱图",
		"api/operations/log_text.go":                  "下发之前与拿到结果之后的核对",
		// 外面的机器的日志单独一个指令，没有「只要应用日志」这一档
		"api/gateway/handler/observe/machine_logs.go":  "一台机器的日志：整个接口要 pod.logs.read",
		"investigate/ai/tools/observe_machine_logs.go": "AI 查一台机器的日志：调用者没有 pod.logs.read 时不下发",
	}
	uses := regexp.MustCompile(`command\.(ActionQueryLogs|QueryLogsParams|ActionQueryMachineLogs|QueryMachineLogsParams)\b`)
	both := regexp.MustCompile(`\bLogKindAll\b`)
	seen := map[string]bool{}
	scanned := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		scanned++
		rel, _ := filepath.Rel(root, path)
		if rel == "intake/agentquery/agentquerytest/station.go" { // 测试用的替身
			return nil
		}
		if both.Match(src) && rel != "shared/model/log_access.go" {
			t.Errorf("%s 自己写了「两类都要」：要哪一类由 model.LogKindFor 按权限给", rel)
		}
		if uses.Match(src) {
			seen[rel] = true
			if registered[rel] == "" {
				t.Errorf("%s 查日志：没有 pod.logs.read 的人不该经它看到容器日志的正文，想清楚之后登记在这里", rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 1000 { // 根路径不对时只扫到一角，下面会误报名单里的「已经不查日志了」
		t.Fatalf("只扫到 %d 个源文件：root 要指到整个主控的文件夹。先改 root，别动名单", scanned)
	}
	for _, f := range slices.Sorted(maps.Keys(registered)) {
		if !seen[f] {
			t.Errorf("%s 已经不查日志了，从名单里去掉", f)
		}
	}
}

// 去掉容器日志时总数读不出来：说解析不了，⛔ 不当成 0 去减（会给出负数）
func TestWithoutContainerLogs_TotalUnreadable(t *testing.T) {
	ask := logCommand(command.QueryLogsParams{Kind: command.LogKindApp})
	for name, c := range map[string]struct {
		total, want string
	}{
		"读得出":  {`,"total":9`, `"total":8`},
		"没有给":  {``, ""},
		"不是个数": {`,"total":"许多"`, ""},
	} {
		res := withoutContainerLogs(ask, &command.Result{Success: true, Output: `{"logs":[{"serviceName":"checkout"},{"serviceName":""}]` + c.total + `}`})
		if c.want == "" && (res.Success || !strings.Contains(res.Error, "总数")) || c.want != "" && !strings.Contains(res.Output, c.want) {
			t.Errorf("%s：%+v", name, res)
		}
	}
}
