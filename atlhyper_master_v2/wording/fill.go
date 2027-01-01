package wording

import (
	"fmt"
	"regexp"
	"strings"
)

// placeholder 「{name}」，或按参数取一个词的「{n|Pod|Pods}」（与前端 lib/format/template.ts 同一种写法）
var placeholder = regexp.MustCompile(`\{(\w+)(?:\|([^|{}]*)\|([^|{}]*))?\}`)

// ShortTime 写进句子里的时刻：带时区，按那个时刻自己的时区写
const ShortTime = "01-02 15:04 MST"

// Fill 填一句文案。args 是键值成对：Fill(t, "n", 3, "list", names)。
// 「{n|单数|复数}」的值是 1 时取前一个，其余取后一个；没给的占位原样留着。填进去的值不再当模板展开
func Fill(template string, args ...any) string {
	if !strings.Contains(template, "{") {
		return template
	}
	return placeholder.ReplaceAllStringFunc(template, func(whole string) string {
		m := placeholder.FindStringSubmatch(whole)
		for i := 0; i+1 < len(args); i += 2 {
			if args[i] != m[1] {
				continue
			}
			value := fmt.Sprint(args[i+1])
			if !strings.Contains(whole, "|") {
				return value
			}
			if value == "1" {
				return m[2]
			}
			return m[3]
		}
		return whole
	})
}
