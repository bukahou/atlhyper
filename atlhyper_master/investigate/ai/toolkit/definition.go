package toolkit

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/common/logger"
)

var log = logger.Module("AI-Toolkit")

// DefinitionFor 某个敏感上限、某份清单下发给模型（或 MCP 客户端）的定义：
//   - 说明后面接上对别的工具的引用（Mentions）：offered 里有的才点名（offered 为 nil = 清单上没有别的工具）；
//   - 档超过上限的用法从参数枚举里去掉（某个取值的全部组合都超过上限时去掉这个取值），只配被去掉的取值用的参数一起去掉；
//   - 说明末尾写明这里拿不到什么、改看什么（按被拦下的用法的稳定键与替代办法渲染）。
//
// 只取决于上限与清单：同一个上限、同一份清单每次渲染逐字相同（提示词缓存）
func (t *Tool) DefinitionFor(ceiling Sensitivity, offered func(name string) bool) llm.ToolDefinition {
	description := t.description + renderMentions(t.mentions, offered)
	note := t.withheldNote(ceiling)
	if note == "" {
		return llm.ToolDefinition{Name: t.name, Description: description, Parameters: t.schemaJSON}
	}
	def := llm.ToolDefinition{Name: t.name, Description: description + "\n" + note, Parameters: t.schemaJSON}
	if dropped := t.droppedValues(ceiling); len(dropped) > 0 {
		if narrowed, err := t.narrowedSchema(dropped); err == nil {
			def.Parameters = narrowed
		} else {
			// 定义期已核对过 schema：走到这里是编程错误。给完整的枚举（执行时照样按用法表拦下）
			log.Error("工具清单裁枚举失败", "tool", t.name, "err", err)
		}
	}
	return def
}

// withheldNote 「这里拿不到」那一句；没有被拦下的用法时为空串
func (t *Tool) withheldNote(ceiling Sensitivity) string {
	var labels, instead []string
	for _, c := range t.cases {
		if c.Access.Sensitivity <= ceiling {
			continue
		}
		if name := LabelName(c.Label); !slices.Contains(labels, name) {
			labels = append(labels, name)
		}
		if c.Instead != "" && !slices.Contains(instead, c.Instead) {
			instead = append(instead, c.Instead)
		}
	}
	if len(labels) == 0 {
		return ""
	}
	return "这里拿不到（不交给 AI）：" + strings.Join(labels, "、") + "。" + strings.Join(instead, "")
}

// droppedValues 参数 → 这个上限下一种用法都用不了的枚举取值（按枚举顺序）
func (t *Tool) droppedValues(ceiling Sensitivity) map[string][]string {
	combos := enumCombos(t.schema, t.caseKeys)
	dropped := map[string][]string{}
	for _, k := range t.caseKeys {
		values, _ := enumOf(t.schema, k)
		for _, v := range values {
			usable := false
			for _, combo := range combos {
				if combo[k] != v {
					continue
				}
				if c, ok := matchCase(t.cases, combo); ok && c.Access.Sensitivity <= ceiling {
					usable = true
					break
				}
			}
			if !usable {
				dropped[k] = append(dropped[k], v)
			}
		}
	}
	return dropped
}

// narrowedSchema 去掉这些取值（与只配它们用的参数）后的 schema（从定义期的 JSON 复制一份改，⛔ 不动工具自己的那份）
func (t *Tool) narrowedSchema(dropped map[string][]string) (json.RawMessage, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(t.schemaJSON, &s); err != nil {
		return nil, err
	}
	for k, values := range dropped {
		prop := s.Properties[k]
		if prop == nil {
			continue
		}
		prop.Enum = slices.DeleteFunc(slices.Clone(prop.Enum), func(e any) bool {
			v, _ := e.(string)
			return slices.Contains(values, v)
		})
	}
	for param, pv := range t.onlyWith {
		if slices.Contains(dropped[pv.Param], pv.Value) {
			delete(s.Properties, param)
			s.Required = slices.DeleteFunc(slices.Clone(s.Required), func(r string) bool { return r == param })
		}
	}
	return json.Marshal(&s)
}
