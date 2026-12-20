// Package toolkit AI 工具的定义：每个工具 = 名称 + 说明 + 参数结构体 + 用法表（权限 × 数据档）+ 处理函数，只在一处定义。
//
// 发给模型的参数 schema 由参数结构体生成；执行前用同一份 schema 校验模型给的参数，再解码进结构体 ——
// 告诉模型的约束与服务端执行的约束是同一份。
// 每种用法要的权限与数据档（S0 / S1 / S2）写在同一张有序的用法表里（Access / Cases），按参数命中第一条；
// 调用一律经 ai/toolbase（权限、敏感上限、审计、下发者、留存都在那一处），本包只定义、只校验参数。
package toolkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// PermissionCheck 判断会看到工具结果的人是否拥有某项权限
type PermissionCheck func(permission string) bool

// 工具读取的数据所需权限。权限名沿用网关权限表的字符串，是两边的契约（网关测试核对它们都在权限表里）。
// 原则：不能经 AI 拿到网关上拿不到的东西。
const (
	PermNone            = ""                  // 不需要额外权限（能进对话 / 分析即可）
	PermClusterRead     = "cluster.read"      // 集群列表、概览（状态与形状）
	PermWorkloadEnvRead = "workload.env.read" // 原始资源对象（含 env 字面值）
	PermEventsRead      = "events.read"       // K8s 事件
	PermSecretRead      = "secret.read"       // ConfigMap 内容（网关上与 Secret 同档）
	PermPodLogsRead     = "pod.logs.read"     // 容器日志
	PermAIOpsRead       = "aiops.read"        // 风险、事件、实体详情
	PermAIAnalyze       = "ai.analyze"        // 触发事件 AI 总结
	PermTracesRead      = "traces.read"       // 链路
	PermLogsRead        = "logs.read"         // OTel 日志正文
	PermSLORead         = "slo.read"          // SLO
	PermCodeRead        = "code.read"         // 已授权仓库的代码、提交
	PermMetricsRead     = "metrics.read"      // 节点指标、容量预测
	PermAPMSummaryRead  = "apm.summary.read"  // APM 聚合：服务、错误分组的形状
	PermCommandsRead    = "commands.read"     // 方案（谁批准、改了什么、结果）
)

// Effect 工具对外界的影响。只在工具定义上标这一处：对外入口的只读 / 破坏性标注、确认闸都从它取
type Effect string

const (
	EffectRead        Effect = "read"        // 只读（不标时的默认值）
	EffectWrite       Effect = "write"       // 会改动状态或产生费用，但可恢复
	EffectDestructive Effect = "destructive" // 改动不可恢复（删除、重启等）
)

// 调用失败的分类（调用方按类型判断，⛔ 不比较文案）
var (
	ErrUnknownTool      = errors.New("工具未注册")
	ErrPermissionDenied = errors.New("权限不足")
	ErrInvalidParams    = errors.New("参数不合法")
	// ErrNotFound 按给的编号、名字查不到对象（与参数不合法同属调用方能改的，单独一类便于统计）
	ErrNotFound = errors.New("查不到对象")
	// ErrCodeBudgetExhausted 这一次调查读代码的次数用完了（代码工具的调用次数，或对代码托管的请求次数）
	ErrCodeBudgetExhausted = errors.New("code_budget_exhausted")
)

// Spec 定义一个工具。P 是参数结构体：字段的 json 标签是参数名，没有 omitempty 的字段是必填，
// jsonschema 标签是给模型看的说明；枚举、取值范围等标签写不了的约束在 Refine 里补。
//
// 用法表二选一（Define 核对）：
//   - 只有一种用法：Permission + Sensitivity（+ Label）就是这种用法
//   - 按参数细分：Cases（Permission 是看得见这个工具要的权限，Sensitivity、Label 不填）
type Spec[P any] struct {
	Name        string
	Description string // 做什么、何时用（系统提示词不再逐个介绍工具）；⛔ 不点名别的工具（点名经 Mentions）
	// Mentions 接在说明后面的、对别的工具的引用（按顺序）：按这次的清单渲染，清单上没有的工具不点名
	Mentions []Mention
	// Permission 看得到、调得了这个工具所需的权限（只有一种用法时也是这种用法要的权限）
	Permission string
	// Sensitivity 只有一种用法时它的数据档；不标 = Define 报错（启动即失败）
	Sensitivity Sensitivity
	// Label 只有一种用法时它的稳定键（页面文案、审计按它取）；形状档可以不填
	Label string
	// Cases 按参数细分的用法（有序，命中第一条）；When 里的参数必须是带枚举的字符串参数，
	// 全部枚举组合都要被某一条命中（Define 核对）
	Cases []AccessCase
	// Effect 工具的影响；不填 = EffectRead
	Effect Effect
	// NoCluster 工具不针对某个集群（如列出集群）：处理函数收到的 clusterID 没有意义，调用方不必提供
	NoCluster bool
	// SectionOf 参数的顶层字段属于哪一栏：设了时 schema 校验没过按位置逐处退回（Field 写到数组下标与字段，Section 按它给），
	// 不设 = 整个算一处 IssueSchema
	SectionOf func(field string) string
	Refine    func(*jsonschema.Schema)
	Handler   func(ctx context.Context, clusterID string, p P) (string, error)
	// Refs 这次调用查过哪些对象（回答旁「引用的数据」、审计的对象用）；不填 = 不算引用
	Refs func(P) []Ref
	// ReadsWithoutHidden 处理函数读数据时就按 Invocation.Hidden 去掉测试工具名单里的行：点名查名单里的对象，
	// 由它按查一个不存在的对象那样回答（条数、说明都与真的不存在相同），底座不再代答「查不到」
	ReadsWithoutHidden bool
	// ViewAt 这种用法被拦下时，人在资源页上去哪儿看（「到资源页查看」）；不填或返回 nil = 没有链接
	ViewAt func(P, AccessCase) *ViewTarget
	// UsedOnlyWith 只配某个枚举取值用的参数（参数名 → 那个取值）：那个取值在某个通道上被拦下、从清单的枚举里去掉时，
	// 这个参数也从那个通道的清单里去掉（执行时照旧认它，硬调的照样按用法表拦下）
	UsedOnlyWith map[string]ParamValue
}

// ParamValue 一个枚举参数取某个值
type ParamValue struct {
	Param string
	Value string
}

// Tool 一个已定义好的工具
type Tool struct {
	name        string
	description string
	schemaJSON  json.RawMessage
	resolved    *jsonschema.Resolved
	permission  string       // 看得见这个工具要的权限
	cases       []AccessCase // 用法表（只有一种用法时一条，When 为空）
	caseKeys    []string     // 用法表细分用到的参数（排好序）
	schema      *jsonschema.Schema
	onlyWith    map[string]ParamValue
	mentions    []Mention
	effect      Effect
	noCluster   bool
	resolve     func(raw []byte) (*Resolved, error)
}

// Resolved 一次调用解析好的参数：命中的用法与查过的对象；Run 执行处理函数（⛔ 不查权限，权限由调用方先判）
type Resolved struct {
	Case AccessCase
	Refs []Ref
	// ReadsWithoutHidden 见 Spec.ReadsWithoutHidden
	ReadsWithoutHidden bool
	// ViewAt 这种用法被拦下时人在资源页上去哪儿看；没有为 nil
	ViewAt *ViewTarget
	run    func(ctx context.Context, clusterID string) (string, error)
}

// Run 执行这次调用
func (r *Resolved) Run(ctx context.Context, clusterID string) (string, error) {
	return r.run(ctx, clusterID)
}

// Define 由参数结构体生成 schema 并定义工具；schema 生成失败、用法表不完整都是编程错误
func Define[P any](spec Spec[P]) (*Tool, error) {
	schema, err := jsonschema.For[P](nil)
	if err != nil {
		return nil, fmt.Errorf("工具 %s 的参数结构体生成 schema 失败: %w", spec.Name, err)
	}
	if spec.Refine != nil {
		spec.Refine(schema)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("工具 %s 的 schema 无效: %w", spec.Name, err)
	}
	var locator *schemaLocator
	if spec.SectionOf != nil {
		if locator, err = newSchemaLocator(schema, spec.SectionOf); err != nil {
			return nil, fmt.Errorf("工具 %s 的 schema 逐处解析失败: %w", spec.Name, err)
		}
	}
	schemaJSON, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("工具 %s 的 schema 序列化失败: %w", spec.Name, err)
	}
	cases, caseKeys, err := accessCases(spec.Name, spec.Permission, spec.Sensitivity, spec.Label, spec.Cases, schema)
	if err != nil {
		return nil, err
	}
	for param, pv := range spec.UsedOnlyWith {
		if _, ok := schema.Properties[param]; !ok {
			return nil, fmt.Errorf("工具 %s 的 UsedOnlyWith：参数 %s 不存在", spec.Name, param)
		}
		if !slices.Contains(caseKeys, pv.Param) {
			return nil, fmt.Errorf("工具 %s 的 UsedOnlyWith：%s 不是用法表细分用到的参数", spec.Name, pv.Param)
		}
		if values, _ := enumOf(schema, pv.Param); !slices.Contains(values, pv.Value) {
			return nil, fmt.Errorf("工具 %s 的 UsedOnlyWith：%s = %q 不在枚举里", spec.Name, pv.Param, pv.Value)
		}
	}

	for _, m := range spec.Mentions {
		if err := m.validate(spec.Name); err != nil {
			return nil, err
		}
	}

	effect := spec.Effect
	if effect == "" {
		effect = EffectRead
	}

	t := &Tool{
		name:        spec.Name,
		description: spec.Description,
		schemaJSON:  schemaJSON,
		resolved:    resolved,
		permission:  spec.Permission,
		cases:       cases,
		caseKeys:    caseKeys,
		schema:      schema,
		onlyWith:    spec.UsedOnlyWith,
		mentions:    slices.Clone(spec.Mentions),
		effect:      effect,
		noCluster:   spec.NoCluster,
	}
	t.resolve = func(raw []byte) (*Resolved, error) {
		params, fields, err := decodeParams[P](resolved, locator, raw)
		if err != nil {
			return nil, err
		}
		c, ok := matchCase(cases, fields)
		if !ok {
			// Define 核对过枚举组合全覆盖，走到这里说明用法表与参数对不上：不执行（失败即关）
			return nil, fmt.Errorf("%w：%s 的这种用法没有登记", ErrInvalidParams, spec.Name)
		}
		r := &Resolved{Case: c, ReadsWithoutHidden: spec.ReadsWithoutHidden, run: func(ctx context.Context, clusterID string) (string, error) {
			return spec.Handler(ctx, clusterID, params)
		}}
		if spec.Refs != nil {
			r.Refs = spec.Refs(params)
		}
		if spec.ViewAt != nil {
			r.ViewAt = spec.ViewAt(params, c)
		}
		return r, nil
	}
	return t, nil
}

// MustDefine Define 的启动期版本：schema 有误直接 panic（编程错误，测试会先发现）
func MustDefine[P any](spec Spec[P]) *Tool {
	t, err := Define(spec)
	if err != nil {
		panic(err)
	}
	return t
}

// decodeParams 先按 schema 校验，再解码进参数结构体（未知字段拒绝）；同时给出参数的原始键值（按用法表命中用）。
// locator 不为 nil 时 schema 没过按位置逐处退回
func decodeParams[P any](resolved *jsonschema.Resolved, locator *schemaLocator, raw []byte) (P, map[string]any, error) {
	var params P
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	var instance any
	if err := json.Unmarshal(raw, &instance); err != nil {
		return params, nil, fmt.Errorf("%w：不是合法的 JSON: %v", ErrInvalidParams, err)
	}
	if err := resolved.Validate(instance); err != nil {
		if locator != nil {
			if issues := locator.issues(instance); len(issues) > 0 {
				return params, nil, &ParamIssuesError{Issues: issues}
			}
		}
		return params, nil, fmt.Errorf("%w：%v", ErrInvalidParams, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&params); err != nil {
		return params, nil, fmt.Errorf("%w：%v", ErrInvalidParams, err)
	}
	fields, _ := instance.(map[string]any)
	return params, fields, nil
}

// Name 工具名
func (t *Tool) Name() string { return t.name }

// Resolve 校验参数并命中用法（不执行、不查权限）
func (t *Tool) Resolve(raw []byte) (*Resolved, error) { return t.resolve(raw) }

// Call 不经底座直接调用这个工具（只给某次分析用的交报告工具：方向是模型 → 服务端，不读数据）：
// 同样先按 schema 校验参数、按命中的用法检查权限
func (t *Tool) Call(ctx context.Context, clusterID string, allow PermissionCheck, raw []byte) (string, error) {
	if allow == nil {
		return "", fmt.Errorf("%w：未提供调用者权限，拒绝调用 %s", ErrPermissionDenied, t.name)
	}
	r, err := t.resolve(raw)
	if err != nil {
		return "", err
	}
	if need := r.Case.Access.Permission; need != PermNone && !allow(need) {
		return "", fmt.Errorf("%w：调用 %s 需要 %s", ErrPermissionDenied, t.name, need)
	}
	return r.Run(ctx, clusterID)
}

// Description 给模型看的说明
func (t *Tool) Description() string { return t.description }

// InputSchema 参数的 JSON Schema（与执行前校验用的是同一份）；调用方不得修改返回的切片
func (t *Tool) InputSchema() json.RawMessage { return t.schemaJSON }

// Effect 工具的影响（只读 / 写 / 破坏性）
func (t *Tool) Effect() Effect { return t.effect }

// NeedsCluster 工具是否针对某一个集群
func (t *Tool) NeedsCluster() bool { return !t.noCluster }

// Cases 这个工具的用法表（有序；只有一种用法时一条）
func (t *Tool) Cases() []AccessCase { return slices.Clone(t.cases) }

// VisibleTo 调用者是否看得到这个工具（按基础权限；allow 为 nil 一律看不到）
func (t *Tool) VisibleTo(allow PermissionCheck) bool {
	if allow == nil {
		return false
	}
	return t.permission == PermNone || allow(t.permission)
}

// Definition 发给模型的定义（说明里引用的工具都当作在清单上；按通道与清单给的用 DefinitionFor）
func (t *Tool) Definition() llm.ToolDefinition {
	return llm.ToolDefinition{Name: t.name, Description: t.description + renderMentions(t.mentions, everyTool), Parameters: t.schemaJSON}
}

func everyTool(string) bool { return true }

// Registry 工具注册表。启动时注册、运行中只读
type Registry struct {
	mu    sync.RWMutex
	tools map[string]*Tool
	order []string
}

// NewRegistry 空注册表
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]*Tool)}
}

// Register 注册工具；重名是编程错误
func (r *Registry) Register(tools ...*Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range tools {
		if _, dup := r.tools[t.name]; dup {
			panic(fmt.Sprintf("工具 %s 重复注册", t.name))
		}
		r.tools[t.name] = t
		r.order = append(r.order, t.name)
	}
}

// Tools 已注册的工具（按注册顺序）
func (r *Registry) Tools() []*Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tools := make([]*Tool, 0, len(r.order))
	for _, name := range r.order {
		tools = append(tools, r.tools[name])
	}
	return tools
}

// Lookup 按名字取工具
func (r *Registry) Lookup(name string) (*Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// Permissions 全部工具可能要求的权限（去重排序；给网关测试核对都在权限表里）
func (r *Registry) Permissions() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var all []string
	for _, t := range r.tools {
		perms := []string{t.permission}
		for _, c := range t.cases {
			perms = append(perms, c.Access.Permission)
		}
		for _, p := range perms {
			if p != PermNone && !slices.Contains(all, p) {
				all = append(all, p)
			}
		}
	}
	slices.Sort(all)
	return all
}

// Names 已注册的工具名（按注册顺序）；nil 注册表为空
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.order)
}
