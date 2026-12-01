// atlhyper_master_v2/aiops/enricher/report_tool.go
// 事件分析的交报告工具 submit_report：模型把结论按结构交上来，服务端按同一份 schema 校验，不再从文字里解析
package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
)

// ReportName 交报告工具的名字
const ReportName = "submit_report"

// 交报告的上限（防止模型写出超长内容；超了 schema 校验就退回，让模型改短）
const (
	maxStatement = 300
	maxBasis     = 500
	maxFindings  = 8
	maxProposals = 5
)

// Findings 事件分析的结构化结论（存进 ai_reports.findings）
type Findings struct {
	Summary    string    `json:"summary" jsonschema:"一两句话的事件总结"`
	RootCause  RootCause `json:"rootCause" jsonschema:"根因：一句话，能对到实体时给实体键"`
	Confirmed  []Finding `json:"confirmed" jsonschema:"证实了的判断，每条带依据（查到的数据）"`
	RuledOut   []Finding `json:"ruledOut" jsonschema:"排除了的可能，每条带依据"`
	Open       []Finding `json:"open" jsonschema:"还不确定的，每条说明缺什么、怎么验证"`
	Confidence float64   `json:"confidence" jsonschema:"对根因的把握，0 到 1"`
}

// RootCause 根因
type RootCause struct {
	Statement string `json:"statement" jsonschema:"根因的一句话，区分直接原因与根本原因"`
	EntityKey string `json:"entityKey,omitempty" jsonschema:"根因实体的键 namespace/type/name（能对上时给）"`
}

// Finding 一条判断
type Finding struct {
	Statement string `json:"statement" jsonschema:"判断本身"`
	Basis     string `json:"basis" jsonschema:"依据：查到了什么数据"`
	EntityKey string `json:"entityKey,omitempty" jsonschema:"涉及的实体键 namespace/type/name（有时给）"`
}

// Proposal 下一步的具体改动（还不执行，由人决定）
type Proposal struct {
	Title     string `json:"title" jsonschema:"改什么，一句话"`
	Rationale string `json:"rationale" jsonschema:"为什么这么改、预期效果"`
	Command   string `json:"command,omitempty" jsonschema:"具体的命令或配置改动（如 kubectl 命令）"`
}

// report 交上来的报告：结论 + 建议
type report struct {
	Findings
	Proposals []Proposal `json:"proposals" jsonschema:"下一步的具体改动，按优先级排"`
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

// newReportTool 只给这一次分析用的交报告工具；交成功的报告放进 box
func newReportTool(box *reportBox) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[report]{
		Name: ReportName,
		Description: "调查完成后调用它交最终报告（只交一次；之后不再调用别的工具）。" +
			"证实了 / 排除了 / 还不确定的各条都要写依据；用与提示词相同的语言写。",
		Permission: toolkit.PermNone,
		Refine: func(s *jsonschema.Schema) {
			limitText := func(obj *jsonschema.Schema, field string, n int) {
				if p := obj.Properties[field]; p != nil {
					p.MaxLength = &n
					min := 1
					p.MinLength = &min
				}
			}
			limitText(s, "summary", maxBasis)
			limitText(s.Properties["rootCause"], "statement", maxStatement)
			for _, field := range []string{"confirmed", "ruledOut", "open"} {
				arr := s.Properties[field]
				n := maxFindings
				arr.MaxItems = &n
				limitText(arr.Items, "statement", maxStatement)
				limitText(arr.Items, "basis", maxBasis)
			}
			props := s.Properties["proposals"]
			n := maxProposals
			props.MaxItems = &n
			limitText(props.Items, "title", maxStatement)
			limitText(props.Items, "rationale", maxBasis)
			zero, one := 0.0, 1.0
			s.Properties["confidence"].Minimum = &zero
			s.Properties["confidence"].Maximum = &one
		},
		Handler: func(_ context.Context, _ string, r report) (string, error) {
			box.mu.Lock()
			defer box.mu.Unlock()
			box.got = &r
			return "报告已收到，调查结束。", nil
		},
	})
}

// storedReport 交上来的报告存库的形态：结论与建议各一段 JSON
func storedReport(r *report) (findings, proposals string, err error) {
	if r.Proposals == nil {
		r.Proposals = []Proposal{}
	}
	f, err := json.Marshal(r.Findings)
	if err != nil {
		return "", "", fmt.Errorf("序列化结论: %w", err)
	}
	p, err := json.Marshal(r.Proposals)
	if err != nil {
		return "", "", fmt.Errorf("序列化建议: %w", err)
	}
	return string(f), string(p), nil
}
