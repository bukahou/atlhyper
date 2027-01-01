package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 调查步骤按工具名显示中日文的说法（前端 ui-ask-*.ts 的 tools 一节）：每个工具都要有，
// 不然步骤里露出工具原名
func TestEveryToolHasStepName(t *testing.T) {
	locales := filepath.Join("..", "..", "..", "..", "atlhyper_web", "src", "i18n", "locales")
	for _, file := range []string{"ui-ask-zh.ts", "ui-ask-ja.ts"} {
		b, err := os.ReadFile(filepath.Join(locales, file))
		if err != nil {
			t.Fatalf("读 %s: %v", file, err)
		}
		text := string(b)
		start := strings.Index(text, "\n  tools: {\n")
		if start < 0 {
			t.Fatalf("%s 里找不到 tools 一节", file)
		}
		block := text[start:]
		block = block[:strings.Index(block, "\n  }")]
		for _, tool := range catalog() {
			if !strings.Contains(block, "\n    "+tool.Name()+": \"") {
				t.Errorf("%s 的 tools 里没有 %s", file, tool.Name())
			}
		}
	}
}
