package goldenfile

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Text 一大段文字写成一行一句，改一个字时差异里只有那一句：原来的每一行以「| 」开头，同一行里后面的几句各另起一行、以「  」开头。
// 句号、分号后面断开；不丢字，照开头的记号能拼回原样
func Text(text string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		mark := "| "
		for {
			cut := strings.IndexAny(line, "。；")
			if cut < 0 || cut+len("。") == len(line) {
				break
			}
			cut += len("。")
			b.WriteString(mark + line[:cut] + "\n")
			line, mark = line[cut:], "  "
		}
		b.WriteString(mark + line + "\n")
	}
	return b.String()
}

// JSON 缩进好的 JSON，一行一个键，键的次序照原来的；不是 JSON 时照原样给
func JSON(raw []byte) string {
	var b bytes.Buffer
	if err := json.Indent(&b, bytes.TrimSpace(raw), "", "  "); err != nil {
		return string(raw) + "\n"
	}
	return b.String() + "\n"
}
