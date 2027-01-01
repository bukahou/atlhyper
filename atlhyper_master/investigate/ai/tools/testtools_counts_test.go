package tools

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/model_v3/testtools"
)

// hiddenNamedCalls 点名查名单命名空间（按命名空间筛）的调用：在没有名单对象的集群里，它们就是「查一个不存在的命名空间」
var hiddenNamedCalls = map[string]string{
	"get_event_history":       `{"namespace":"` + hiddenNS + `"}`,
	"get_event_history/pod":   `{"namespace":"` + hiddenNS + `","involved_name":"tool-a"}`,
	"query_errors":            `{"action":"list","namespace":"` + hiddenNS + `"}`,
	"query_cluster/get_event": `{"action":"get_events","kind":"Event","namespace":"` + hiddenNS + `"}`,
	"query_middleware":        `{"name":"redis/` + hiddenNS + `/tool-a"}`,
	"list_changes":            `{"entity":"` + hiddenNS + `/deployment/tool-a"}`,
}

// invokeResult 一次调用交给模型的东西：结果文字或失败说明
func invokeResult(t *testing.T, b toolbase.Base, c toolbase.Caller, name, params string) string {
	t.Helper()
	tool, _, _ := strings.Cut(name, "/")
	res, err := b.Invoke(context.Background(), c, toolbase.Call{ClusterID: "c1", Name: tool, Params: params})
	if err != nil {
		return "ERR " + err.Error()
	}
	return normalizedJSON(res.ForModel)
}

// normalizedJSON JSON 结果按同一种键序重排（底座去掉条目后会重新序列化，键序与原样交出的不同；比的是字段与值）
func normalizedJSON(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// coverageBase 按夹具装好工具底座：withHidden 时集群里混着名单命名空间的对象；list 是底座要藏的名单
func coverageBase(t *testing.T, withHidden bool, list testtools.List) toolbase.Base {
	t.Helper()
	f := coverageFixture(withHidden)
	b, err := toolbase.NewToolBase(hiddenCoverageRegistry(f, &hiddenAgent{withHidden: withHidden, honorsHidden: true}), &auditRows{}, toolbase.Options{TestTools: list})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 对话、深度分析、复盘：混着名单对象的集群按名单藏之后，每个工具交给模型的结果与「集群里根本没有这些对象」时逐字相同 ——
// 明细去掉了，条数、总数、「共 N 条」、汇总也跟着减；点名查名单命名空间与查一个不存在的命名空间逐字相同。
// 放在假时钟里：query_programs 的结果带着按「现在」算的起止，两次调用跨了一秒就不同
func TestHiddenResultsMatchClusterWithoutThem(t *testing.T) {
	synctest.Test(t, hiddenResultsMatchClusterWithoutThem)
}

func hiddenResultsMatchClusterWithoutThem(t *testing.T) {
	time.Sleep(time.Until(coverageSeen.Add(10 * time.Minute))) // 假时钟从 2000 年起，拨到夹具的「现在」
	hiddenWorld := coverageBase(t, true, coverageHidden)
	cleanWorld := coverageBase(t, false, testtools.List{})
	calls := map[string]string{}
	for name, params := range hiddenCoverageCalls {
		calls[name] = params
	}
	for name, params := range hiddenNamedCalls {
		calls[name+"#named"] = params
	}
	names := make([]string, 0, len(calls))
	for name := range calls {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, c := range everyChannel() {
		if c.Channel == toolbase.ChannelMCP {
			continue
		}
		for _, key := range names {
			name, _, _ := strings.Cut(key, "#")
			got := invokeResult(t, hiddenWorld, c, name, calls[key])
			want := invokeResult(t, cleanWorld, c, name, calls[key])
			if got != want {
				t.Errorf("%s %s：与集群里没有名单对象时不同\n藏之后：%s\n应为：  %s", c.Channel, key, got, want)
			}
		}
	}
}

// 阳性对照：名单为空时混进去的对象照样算进结果（夹具是活的）；MCP 不藏，结果与名单为空时相同、数里含名单对象
func TestHiddenCountsPositiveControls(t *testing.T) {
	cleanWorld := coverageBase(t, false, testtools.List{})
	unlisted := coverageBase(t, true, testtools.List{})
	listed := coverageBase(t, true, coverageHidden)
	chat, mcp := everyChannel()[0], everyChannel()[3]
	// 这几个工具的数里一定含名单对象：名单为空时与干净的集群不同
	for _, key := range []string{"get_event_history", "query_errors", "query_logs", "query_traces", "query_routing", "list_changes", "get_event_history/pod#named", "query_errors#named"} {
		name, _, _ := strings.Cut(key, "#")
		params := hiddenCoverageCalls[name]
		if p, ok := hiddenNamedCalls[name]; ok && strings.HasSuffix(key, "#named") {
			params = p
		}
		if invokeResult(t, unlisted, chat, name, params) == invokeResult(t, cleanWorld, chat, name, params) {
			t.Errorf("阳性对照 %s：名单为空时应看得到混进去的对象", key)
		}
		if got, want := invokeResult(t, listed, mcp, name, params), invokeResult(t, unlisted, mcp, name, params); got != want {
			t.Errorf("MCP %s 不应藏：\n%s\n%s", key, got, want)
		}
	}
	if got := invokeResult(t, listed, mcp, "get_event_history", `{"namespace":"`+hiddenNS+`"}`); !strings.Contains(got, `"count":2`) {
		t.Errorf("MCP 点名查名单命名空间应照常看到 2 条：%s", got)
	}
}
