package goldenfile

import (
	"fmt"
	"strings"
)

// Tool 给模型（或外部 AI 客户端）的一个工具
type Tool struct {
	Name, Description string
	// Note 名字后面另注明的几样（如 strict）；没有为空
	Note string
	// Parameters 参数结构（JSON Schema）
	Parameters []byte
}

func (t Tool) text() string {
	return Text(t.Description) + "参数" + t.Note + "：\n" + JSON(t.Parameters)
}

// ToolList 一份工具清单：先照原来的次序列全部名字，再写每个的说明与参数；than 里有同名又完全一样的不再写一遍
func ToolList(who string, tools, than []Tool) string {
	same := map[string]string{}
	for _, tool := range than {
		same[tool.Name] = tool.text()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s的工具，%d 个 ===\n", who, len(tools))
	for _, tool := range tools {
		b.WriteString(tool.Name + "\n")
	}
	b.WriteString("\n")
	for _, tool := range tools {
		if text := tool.text(); same[tool.Name] != text {
			fmt.Fprintf(&b, "--- %s的 %s ---\n%s\n", who, tool.Name, text)
		}
	}
	return b.String()
}
