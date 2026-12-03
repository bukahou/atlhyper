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
	"AtlHyper/atlhyper_master_v2/model"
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

// newReportTool 只给这一次分析用的交报告工具；交成功的报告放进 box
func newReportTool(box *reportBox) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[report]{
		Name: ReportName,
		Description: "调查完成后调用它交最终报告（只交一次；之后不再调用别的工具）。" +
			"证实了 / 排除了 / 还不确定的各条都要写依据；用与提示词相同的语言写。" +
			"能直接执行的建议在 proposals[].change 里写成具体改动（会生成待批准的方案，人批准后执行并观察，没达标自动改回去）；拿不准的不要写 change。",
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
			if change := props.Items.Properties["change"]; change != nil {
				changeKinds := make([]any, len(model.PlanChangeKinds))
				for i, k := range model.PlanChangeKinds {
					changeKinds[i] = k
				}
				change.Properties["kind"].Enum = changeKinds
				kinds := make([]any, len(model.PlanTargetKinds))
				for i, k := range model.PlanTargetKinds {
					kinds[i] = k
				}
				change.Properties["target"].Properties["kind"].Enum = kinds
			}
		},
		Handler: func(_ context.Context, _ string, r report) (string, error) {
			// 能执行的改动按执行前同一套规则校验；不合格就退回，让模型改了再交（⛔ 不悄悄丢掉）
			for i, p := range r.Proposals {
				if p.Change != nil {
					if err := p.Change.Validate(); err != nil {
						return "", fmt.Errorf("%w：proposals[%d].change：%v", toolkit.ErrInvalidParams, i, err)
					}
				}
			}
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
