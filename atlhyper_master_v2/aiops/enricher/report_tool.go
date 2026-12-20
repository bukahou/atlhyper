// atlhyper_master_v2/aiops/enricher/report_tool.go
// 事件分析的交报告工具 submit_report：模型把结论按结构交上来，服务端按同一份 schema 校验，不再从文字里解析
package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// ReportName 交报告工具的名字
const ReportName = "submit_report"

// 交报告的上限（防止模型写出超长内容）。写进字段说明给模型看，交上来后由 checkReport 逐处检查；
// ⛔ 不放进 schema 的 maxLength / maxItems：strict 的厂商会把这些约束去掉，模型看不到却会被退回
const (
	maxStatement = 300
	maxBasis     = 500
	maxFindings  = 8
	maxProposals = 5
	maxPointKey  = 40
)

// report 交上来的报告：结论 + 建议
type report struct {
	model.InvestigationFindings
	Proposals []model.InvestigationProposal `json:"proposals" jsonschema:"下一步的具体改动，按优先级排"`
}

// reportBox 收下一次分析交的报告（同一次分析里交成功一次就收尾）
type reportBox struct {
	mu  sync.Mutex
	got *report
}

func (b *reportBox) take() *report {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.got
}

// findingLists 结论里的三组判断（schema 说明与检查共用；字段名就是它所在的栏）
var findingLists = []string{"confirmed", "ruledOut", "open"}

// 报告的各栏（退回的每一处属于哪一栏；页面按它说哪一栏不合格）
const (
	SectionSummary    = "summary"
	SectionRootCause  = "rootCause"
	SectionConfirmed  = "confirmed"
	SectionRuledOut   = "ruledOut"
	SectionOpen       = "open"
	SectionConfidence = "confidence"
	SectionProposals  = "proposals"        // 建议的条数、标题、理由
	SectionChange     = "change"           // 建议里能直接执行的改动
	SectionCodeLocs   = fieldCodeLocations // 代码位置
	SectionCodeFixes  = fieldCodeFixes     // 代码修改建议
	SectionStructure  = "structure"        // 结构不合（schema 校验没过，分不出哪一栏）
)

// newReportTool 只给这一次分析用的交报告工具；交成功的报告放进 box。
// targets 核对改动的对象与容器在不在集群里（nil = 不核对）；incidentID 只用于日志；
// toolNames 工具注册表里的名字（正文里出现就退回：读的人看不懂内部叫法）
func newReportTool(box *reportBox, incidentID string, targets TargetChecker, code reportCode, toolNames ...string) *toolkit.Tool {
	check := reportTargets{incidentID: incidentID, checker: targets, toolNames: append(slices.Clone(toolNames), ReportName), code: code}
	return toolkit.MustDefine(toolkit.Spec[report]{
		Name: ReportName,
		Description: "调查完成后调用它交最终报告（只交一次；之后不再调用别的工具）。" +
			"证实了 / 排除了 / 还不确定的各条都要写依据；用与提示词相同的语言写。各字段的字数、条数上限写在字段说明里，超了会退回。" +
			"能直接执行的建议在 proposals[].change 里写成具体改动；拿不准的不要写 change。" + reportChangeHandling(),
		Permission:  toolkit.PermNone,
		Sensitivity: toolkit.S0Shape, // 方向是模型 → 服务端，不读数据
		Refine: func(s *jsonschema.Schema) {
			text := func(obj *jsonschema.Schema, field string, n int) {
				if p := obj.Properties[field]; p != nil {
					p.Description += fmt.Sprintf("（必填，不超过 %d 字）", n)
				}
			}
			text(s, "summary", maxBasis)
			text(s.Properties["rootCause"], "statement", maxStatement)
			for _, field := range findingLists {
				arr := s.Properties[field]
				arr.Description += fmt.Sprintf("（最多 %d 条；没有就交空数组）", maxFindings)
				text(arr.Items, "statement", maxStatement)
				text(arr.Items, "basis", maxBasis)
				text(arr.Items, "key", maxPointKey)
				arr.Items.Required = append(arr.Items.Required, "key")
				arrayOnly(arr)
			}
			props := s.Properties["proposals"]
			arrayOnly(props)
			props.Description += fmt.Sprintf("（最多 %d 条；没有就交空数组）", maxProposals)
			text(props.Items, "title", maxStatement)
			text(props.Items, "rationale", maxBasis)
			s.Properties["confidence"].Description += "（0 到 1 之间的小数）"
			refineCodeColumns(s, text)
			if change := props.Items.Properties["change"]; change != nil {
				changeKinds := make([]any, len(model.ReportChangeKinds))
				for i, k := range model.ReportChangeKinds {
					changeKinds[i] = k
				}
				change.Properties["kind"].Enum = changeKinds
				// 抓剖析只由规则提：只有它用的几项不给模型
				for _, field := range model.CaptureProfileFields {
					delete(change.Properties, field)
					change.Required = slices.DeleteFunc(change.Required, func(r string) bool { return r == field })
				}
				kinds := make([]any, len(model.PlanTargetKinds))
				for i, k := range model.PlanTargetKinds {
					kinds[i] = k
				}
				change.Properties["target"].Properties["kind"].Enum = kinds
				// int32 推出来的取值范围 strict 下会被去掉；副本数的范围由解码进 int32 与执行前的校验管
				change.Properties["replicas"].Minimum, change.Properties["replicas"].Maximum = nil, nil
				// requests / limits 在模型里是 map；交报告时把能改的资源项列成字段（任意键的对象 strict 下只能交 {}）
				for _, part := range []string{"requests", "limits"} {
					change.Properties[part] = resourceListSchema(change.Properties[part].Description)
				}
			}
		},
		Handler: func(ctx context.Context, clusterID string, r report) (string, error) {
			if err := checkReport(ctx, &r, clusterID, check); err != nil {
				return "", err // 逐处说清哪里不合格，让模型改了再交（⛔ 不悄悄丢掉或截断）
			}
			r.CodeOrigin = check.code.origin // 新旧判断由后端存：这一次调查上下文里后端定位的那一份
			box.mu.Lock()
			defer box.mu.Unlock()
			box.got = &r
			return "报告已收到，调查结束。", nil
		},
	})
}

// resourceListSchema 能改的资源项（command.ResourceKeys）各一个字段，值是 K8s 数量写法
func resourceListSchema(description string) *jsonschema.Schema {
	keys := make([]string, 0, len(command.ResourceKeys))
	for k := range command.ResourceKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := &jsonschema.Schema{Type: "object", Description: description, Properties: map[string]*jsonschema.Schema{},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
	for _, k := range keys {
		out.Properties[k] = &jsonschema.Schema{Type: "string", Description: "K8s 数量写法，如 cpu 500m、memory 512Mi"}
	}
	return out
}

// checkReport 逐处检查字数、条数、范围与改动能不能执行（含对象与容器在不在 clusterID 这个集群里），一次说清所有问题（模型改一次就能交上）。
// 被退回的值只记数值与改动这类短值；正文类的字段（结论、依据）只报字数，⛔ 不带原文
func checkReport(ctx context.Context, r *report, clusterID string, targets reportTargets) error {
	var issues []toolkit.ParamIssue
	add := func(section, field, cat, detail, value string) {
		issues = append(issues, toolkit.ParamIssue{Field: field, Category: cat, Section: section, Detail: detail, Value: value})
	}
	text := func(section, field, v string, n int) {
		switch c := utf8.RuneCountInString(v); {
		case strings.TrimSpace(v) == "":
			add(section, field, toolkit.IssueEmpty, "不能为空", "")
		case c > n:
			// 给留了余量的目标：模型数不准字数，只说「改短」时常常改完还超
			add(section, field, toolkit.IssueTooLong, fmt.Sprintf("超过 %d 字（有 %d 字）：请删到 %d 字以内再交（按字符数，一个汉字算一个）", n, c, n*4/5), "")
		}
		for _, name := range toolkit.MentionedNames(v, targets.toolNames) {
			add(section, field, toolkit.IssueInvalidValue, toolNameDetail(name), name)
		}
	}
	text(SectionSummary, "summary", r.Summary, maxBasis)
	text(SectionRootCause, "rootCause.statement", r.RootCause.Statement, maxStatement)
	firstAt := map[string]string{} // 判断的标识 → 第一次出现的位置
	for i, list := range [][]model.InvestigationPoint{r.Confirmed, r.RuledOut, r.Open} {
		field := findingLists[i]
		if len(list) > maxFindings {
			add(field, field, toolkit.IssueTooMany, fmt.Sprintf("最多 %d 条（有 %d 条），请合并或挑最要紧的", maxFindings, len(list)), strconv.Itoa(len(list)))
		}
		for j, p := range list {
			at := fmt.Sprintf("%s[%d]", field, j)
			text(field, at+".statement", p.Statement, maxStatement)
			text(field, at+".basis", p.Basis, maxBasis)
			switch key := strings.TrimSpace(p.Key); {
			case key == "":
				add(field, at+".key", toolkit.IssueEmpty, "不能为空：给这条判断一个短标识", "")
			case utf8.RuneCountInString(key) > maxPointKey:
				add(field, at+".key", toolkit.IssueTooLong, fmt.Sprintf("超过 %d 个字符", maxPointKey), "")
			case firstAt[key] != "":
				// 同一个判断（标识相同）只能在一栏里出现一次：按结构查，⛔ 不比对正文
				add(field, at+".key", toolkit.IssueInvalidValue,
					fmt.Sprintf("与 %s 是同一个判断（标识相同）：同一个判断只能放进证实了、排除了、还不确定其中一栏，且只写一条", firstAt[key]), toolkit.ClipValue(key))
			default:
				firstAt[key] = at
			}
		}
	}
	if r.Confidence < 0 || r.Confidence > 1 {
		add(SectionConfidence, "confidence", toolkit.IssueOutOfRange, "要在 0 到 1 之间", strconv.FormatFloat(r.Confidence, 'g', -1, 64))
	}
	if len(r.Proposals) > maxProposals {
		add(SectionProposals, "proposals", toolkit.IssueTooMany, fmt.Sprintf("最多 %d 条（有 %d 条）", maxProposals, len(r.Proposals)), strconv.Itoa(len(r.Proposals)))
	}
	for i, p := range r.Proposals {
		text(SectionProposals, fmt.Sprintf("proposals[%d].title", i), p.Title, maxStatement)
		text(SectionProposals, fmt.Sprintf("proposals[%d].rationale", i), p.Rationale, maxBasis)
		if p.Change != nil {
			// 能执行的改动按执行前同一套规则校验，再对照集群里实际有的对象与容器，各处一次列全
			prefix := fmt.Sprintf("proposals[%d].change", i)
			issues = append(issues, targets.withTargetIssues(clusterID, prefix, p.Change, changeIssues(prefix, p.Change))...)
		}
	}
	targets.code.checkCode(ctx, r, text, add)
	if len(issues) > 0 {
		return &toolkit.ParamIssuesError{Issues: issues}
	}
	return nil
}

// toolNameDetail 正文里出现工具名时回给模型的那句（报告与复盘共用）
func toolNameDetail(name string) string {
	return fmt.Sprintf("正文里出现了工具名 %s：这是给人看的文字，改写成查的是什么、查到了什么（如「这段时间查不到这个服务的日志」），不写工具名", name)
}

// storedReport 交上来的报告存库的形态：结论与建议各一段 JSON
func storedReport(r *report) (findings, proposals string, err error) {
	if r.Proposals == nil {
		r.Proposals = []model.InvestigationProposal{}
	}
	f, err := json.Marshal(r.InvestigationFindings)
	if err != nil {
		return "", "", fmt.Errorf("序列化结论: %w", err)
	}
	p, err := json.Marshal(r.Proposals)
	if err != nil {
		return "", "", fmt.Errorf("序列化建议: %w", err)
	}
	return string(f), string(p), nil
}
