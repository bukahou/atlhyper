package charttest

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "用现在渲染的结果改写 testdata 里的基准")

// secretValue 生成的密钥每次都不同：基准里只留长度
var secretValue = regexp.MustCompile(`(?m)^(  [A-Z_]+): (\S+)$`)

// secretChecksum 由生成的密钥算出来，同样每次不同
var secretChecksum = regexp.MustCompile(`(?m)^( +checksum/secret): [0-9a-f]{64}$`)

func goldenText(m manifest) string {
	text := secretChecksum.ReplaceAllString(strings.TrimSpace(m.text), "$1: <密钥的校验和>")
	if m.kind == "Secret" {
		text = secretValue.ReplaceAllStringFunc(text, func(line string) string {
			parts := secretValue.FindStringSubmatch(line)
			return fmt.Sprintf("%s: <base64，%d 个字符>", parts[1], len(parts[2]))
		})
	}
	return text
}

// 渲染结果与 testdata 里的基准一致：改模板时，差别要在提交里看得见。full 是全文；别的几种只写与 full 不同的对象。
// 有意改了之后：go test ./deploy/helm/charttest -run Golden -update
func TestGolden(t *testing.T) {
	all := variants(t)
	full := map[string]string{}
	for _, m := range mustRender(t, all["full"]) {
		full[m.kind+"/"+m.name] = goldenText(m)
	}
	for name, r := range all {
		t.Run(name, func(t *testing.T) {
			var got strings.Builder
			seen := map[string]bool{}
			for _, m := range mustRender(t, r) {
				id := m.kind + "/" + m.name
				seen[id] = true
				if text := goldenText(m); name != "full" && text == full[id] {
					fmt.Fprintf(&got, "---\n# 与 full 相同：%s\n", id)
				} else {
					fmt.Fprintf(&got, "---\n%s\n", text)
				}
			}
			for _, m := range mustRender(t, all["full"]) {
				if id := m.kind + "/" + m.name; !seen[id] {
					fmt.Fprintf(&got, "---\n# full 里有、这里没有：%s\n", id)
				}
			}
			path := filepath.Join("testdata", name+".yaml")
			if *update {
				if err := os.WriteFile(path, []byte(got.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != string(want) {
				t.Errorf("与基准 %s 不同，从这里开始：\n%s\n是有意改的就加 -update 重新生成", path, firstDifference(string(want), got.String()))
			}
		})
	}
}

func firstDifference(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(w) || i < len(g); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return fmt.Sprintf("第 %d 行\n- %s\n+ %s", i+1, a, b)
		}
	}
	return "没有差别"
}
