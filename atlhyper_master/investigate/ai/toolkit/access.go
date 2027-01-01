package toolkit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Sensitivity 数据档（与权限等级正交）：这份数据能不能离开本系统、离开到哪，由 investigate/ai/toolbase 的通道表按它判断
type Sensitivity int

const (
	sensitivityUnset Sensitivity = iota // 没标：Define 报错
	S0Shape                             // 形状：状态、计数、风险、变更、名字
	S1Content                           // 内容：日志正文与属性（含容器日志）、链路错误信息、env 字面值、代码、提交、对象原文
	S2Credential                        // 凭据：ConfigMap 内容、仓库里的凭据类文件（Secret 维持永远读不到）
)

var sensitivityNames = map[Sensitivity]string{S0Shape: "S0", S1Content: "S1", S2Credential: "S2"}

// String 稳定的写法（存库、审计、步骤 JSON 都用它）：S0 / S1 / S2；没标为空串
func (s Sensitivity) String() string { return sensitivityNames[s] }

// Valid 是不是三档之一
func (s Sensitivity) Valid() bool { _, ok := sensitivityNames[s]; return ok }

// ParseSensitivity 按稳定写法认档；认不出 ok = false
func ParseSensitivity(name string) (Sensitivity, bool) {
	for s, n := range sensitivityNames {
		if n == name {
			return s, true
		}
	}
	return sensitivityUnset, false
}

// MarshalText JSON 里写稳定写法
func (s Sensitivity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// UnmarshalText 认稳定写法；空串为没标（旧数据），其余认不出的报错
func (s *Sensitivity) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		*s = sensitivityUnset
		return nil
	}
	v, ok := ParseSensitivity(string(b))
	if !ok {
		return fmt.Errorf("认不出的数据档 %q", b)
	}
	*s = v
	return nil
}

// Access 一种用法要的权限与它的数据档
type Access struct {
	Permission  string      `json:"permission"`
	Sensitivity Sensitivity `json:"sensitivity"`
}

// AccessCase 按参数细分的一种用法。When 全部相等才命中（空 = 兜底），按顺序取第一个命中的
type AccessCase struct {
	When   map[string]string // 参数名（json 标签）→ 取值
	Access Access
	// Label 这种用法的稳定键（container_logs、configmap_data、logs …）：页面文案与审计按它取；形状档可以为空
	Label string
	// Instead 这种用法在某个通道上被拦下时的替代办法（给模型的话）：渲染进工具说明末尾与被拦下时的结果。
	// 只点名同一个工具里不会被拦的动作，别的数据写成「看什么」而不写工具名（各通道的工具清单不同）
	Instead string
	// Match 按不是枚举的参数细分（如按文件名）：给了时 When 与 Match 都满足才命中。
	// 它命中的只是全部枚举组合里的一部分，用法表里必须另有不带 Match 的一条兜住（Define 按枚举组合核对覆盖时不算它）
	Match func(fields map[string]any) bool
}

// matchCase 按参数的原始键值命中第一条用法
func matchCase(cases []AccessCase, fields map[string]any) (AccessCase, bool) {
	for _, c := range cases {
		if caseMatches(c, fields) {
			return c, true
		}
	}
	return AccessCase{}, false
}

func caseMatches(c AccessCase, fields map[string]any) bool {
	if c.Match != nil && !c.Match(fields) {
		return false
	}
	for k, want := range c.When {
		got, ok := fields[k].(string)
		if !ok || got != want {
			return false
		}
	}
	return true
}

// accessCases 由 Spec 的两种写法得出用法表（与细分用到的参数名，排好序），并核对：标了档、两种写法只用一种、
// When 里的参数都是带枚举的字符串参数、全部枚举组合（含不填）都被某一条命中
func accessCases(tool, permission string, sensitivity Sensitivity, label string, cases []AccessCase, schema *jsonschema.Schema) ([]AccessCase, []string, error) {
	if len(cases) == 0 {
		if !sensitivity.Valid() {
			return nil, nil, fmt.Errorf("工具 %s 没有标数据档（Sensitivity 或 Cases 二选一）", tool)
		}
		return []AccessCase{{Access: Access{Permission: permission, Sensitivity: sensitivity}, Label: label}}, nil, nil
	}
	if sensitivity != sensitivityUnset || label != "" {
		return nil, nil, fmt.Errorf("工具 %s 给了 Cases，就不再写 Sensitivity / Label", tool)
	}
	var keys []string
	for i, c := range cases {
		if !c.Access.Sensitivity.Valid() {
			return nil, nil, fmt.Errorf("工具 %s 的第 %d 种用法没有标数据档", tool, i+1)
		}
		for k, v := range c.When {
			values, err := enumOf(schema, k)
			if err != nil {
				return nil, nil, fmt.Errorf("工具 %s 的第 %d 种用法：%w", tool, i+1, err)
			}
			if !slices.Contains(values, v) {
				return nil, nil, fmt.Errorf("工具 %s 的第 %d 种用法：%s = %q 不在枚举里", tool, i+1, k, v)
			}
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	slices.Sort(keys)
	// 覆盖按枚举组合核对：带 Match 的用法只命中其中一部分，不算
	plain := slices.DeleteFunc(slices.Clone(cases), func(c AccessCase) bool { return c.Match != nil })
	for _, combo := range enumCombos(schema, keys) {
		if _, ok := matchCase(plain, combo); !ok {
			return nil, nil, fmt.Errorf("工具 %s 的用法表没有覆盖 %s", tool, describeCombo(keys, combo))
		}
	}
	return slices.Clone(cases), keys, nil
}

// enumCombos 细分用到的参数的全部取值组合（每个参数：枚举里的每个值，非必填的再加上不填）
func enumCombos(schema *jsonschema.Schema, keys []string) []map[string]any {
	combos := []map[string]any{{}}
	for _, k := range keys {
		values, _ := enumOf(schema, k)
		var next []map[string]any
		for _, combo := range combos {
			if !slices.Contains(schema.Required, k) {
				next = append(next, combo) // 不填
			}
			for _, v := range values {
				c := make(map[string]any, len(combo)+1)
				for ck, cv := range combo {
					c[ck] = cv
				}
				c[k] = v
				next = append(next, c)
			}
		}
		combos = next
	}
	return combos
}

// enumOf 某个参数的枚举（必须是字符串枚举）
func enumOf(schema *jsonschema.Schema, key string) ([]string, error) {
	prop, ok := schema.Properties[key]
	if !ok {
		return nil, fmt.Errorf("参数 %s 不存在", key)
	}
	if len(prop.Enum) == 0 {
		return nil, fmt.Errorf("参数 %s 没有枚举，不能用来细分用法", key)
	}
	out := make([]string, 0, len(prop.Enum))
	for _, v := range prop.Enum {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("参数 %s 的枚举不是字符串", key)
		}
		out = append(out, s)
	}
	return out, nil
}

func describeCombo(keys []string, combo map[string]any) string {
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if v, ok := combo[k]; ok {
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		} else {
			parts = append(parts, k+" 不填")
		}
	}
	return strings.Join(parts, "、")
}

// 用法的稳定键（AccessCase.Label）：页面按它出中日文、审计按它记。新增一个键要同时加进 Labels 与规格的 AIDataLabel 枚举（测试核对）
const (
	LabelContainerLogs  = "container_logs"  // 容器 stdout / stderr
	LabelConfigMapData  = "configmap_data"  // ConfigMap 内容
	LabelLogs           = "logs"            // OTel 日志正文与属性
	LabelTraces         = "traces"          // 链路（错误信息、瀑布图）
	LabelWorkloadObject = "workload_object" // 资源原始对象（含 env 字面值）
	LabelCode           = "code"            // 代码、提交
	LabelCredentialFile = "credential_file" // 仓库里按文件名公认装凭据的文件（.env、私钥、tfvars …）
	LabelPrograms       = "programs"        // 机器上每个程序的名字与用量
)

// Labels 全部稳定键
func Labels() []string {
	return []string{LabelContainerLogs, LabelConfigMapData, LabelLogs, LabelTraces, LabelWorkloadObject, LabelCode, LabelCredentialFile, LabelPrograms}
}

// labelNames 稳定键 → 给模型看的叫法（工具说明末尾「这里拿不到」、被拦下时的结果、回放都用这一份；页面的叫法在语言文件里）
var labelNames = map[string]string{
	LabelContainerLogs:  "容器日志",
	LabelConfigMapData:  "ConfigMap 内容",
	LabelLogs:           "日志正文",
	LabelTraces:         "链路",
	LabelWorkloadObject: "资源的原始对象",
	LabelCode:           "代码与提交",
	LabelCredentialFile: "凭据类文件",
	LabelPrograms:       "机器上的程序名与用量",
}

// LabelName 稳定键给模型看的叫法；空串或没登记的写「这部分内容」
func LabelName(label string) string {
	if name, ok := labelNames[label]; ok {
		return name
	}
	return "这部分内容"
}

// ViewTarget 资源页上的一个对象（被拦下时「到资源页查看」指向它）：Kind 是小写的 K8s 类型，集群级对象 Namespace 为空
type ViewTarget struct {
	Kind      string
	Namespace string
	Name      string
}
