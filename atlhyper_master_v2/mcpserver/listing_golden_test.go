package mcpserver

import (
	"encoding/json"
	"flag"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master/shared/goldenfile"
)

var updateListing = flag.Bool("update-listing", false, "按现在的代码重写 testdata/listing.golden")

// 外部 AI 客户端连上来看到的与对照文件逐行相同：用法说明、各级的工具清单（名字、说明、标注、参数结构，含 cluster_id）。
// 从客户端那一头读，工具与开放名单都是真的
func TestMCPListing_SameAsRecorded(t *testing.T) {
	h := newIncidentHarness(t)
	read := func(token string) (instructions string, tools []goldenfile.Tool) {
		session := h.mustConnect(t, token)
		listed, err := session.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range listed.Tools {
			tools = append(tools, recordedTool(t, tool))
		}
		return session.InitializeResult().Instructions, tools
	}
	instructions, top := read(tokenLevel2)
	if len(top) != len(exposedTools) {
		t.Fatalf("2 级看到 %d 个工具，开放名单里有 %d 个", len(top), len(exposedTools))
	}
	var b strings.Builder
	b.WriteString("=== 2 级的用法说明 ===\n" + goldenfile.Text(instructions) + "\n")
	b.WriteString(goldenfile.ToolList("2 级", top, nil))
	for _, level := range []struct{ name, token string }{{"1 级", tokenLevel1}, {"0 级", tokenLevel0}} {
		said, tools := read(level.token)
		if said != instructions {
			b.WriteString("=== " + level.name + "的用法说明 ===\n" + goldenfile.Text(said) + "\n")
		}
		b.WriteString(goldenfile.ToolList(level.name, tools, top))
	}
	goldenfile.Check(t, "testdata/listing.golden", b.String(), *updateListing, "go test . -run TestMCPListing_SameAsRecorded -update-listing")
}

func recordedTool(t *testing.T, tool *mcp.Tool) goldenfile.Tool {
	t.Helper()
	schema, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := json.Marshal(tool.Annotations)
	if err != nil {
		t.Fatal(err)
	}
	return goldenfile.Tool{Name: tool.Name, Description: tool.Description, Note: "（标注 " + string(notes) + "）", Parameters: schema}
}
