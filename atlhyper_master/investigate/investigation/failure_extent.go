// failure_extent.go 请求失败了几成由程序给：同一个数写进材料，也拿来核对交上来的报告说的是全部还是一部分
package investigation

import (
	"fmt"
	"strconv"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// SectionExtent 报告里说明「全部还是一部分」的那一栏（退回时说的栏名）
const SectionExtent = fieldFailureExtent

const (
	fieldFailureExtent = "failureExtent"

	extentAll  = "all"  // 几乎每个请求都失败
	extentSome = "some" // 只有一部分失败
	extentNone = "none" // 没有请求失败，或这起事件说的不是请求失败

	// allFailingFrom 失败到这么多（百分数）才说得上全部；someFailingUpTo 到这么多就不算一部分了
	allFailingFrom  = 95
	someFailingUpTo = 99.5
)

// failingPercentOf 这起事件的请求失败了百分之几：与标题、列表、通知写的是同一个数（事件记着的「出了什么事」）；
// 说的不是请求失败、没有数的为 nil
func failingPercentOf(inc *database.AIOpsIncident) *float64 {
	latest := aiops.ParseHappenedRecord(inc.HappenedJSON).Latest
	if latest == nil || latest.Problem == nil {
		return nil
	}
	switch p := latest.Problem; {
	case p.Usual != nil && p.Usual.Unit == aiops.UsualPercent:
		return p.Usual.Now
	case p.Level != nil && p.Level.Unit == aiops.UsualPercent:
		now := p.Level.Now
		return &now
	}
	return nil
}

// describeFailing 事件概要里的一行；说不出几成的为空串
func describeFailing(inc *database.AIOpsIncident) string {
	pct := failingPercentOf(inc)
	if pct == nil {
		return ""
	}
	return fmt.Sprintf("\n  请求失败的比例: %s%%（从坏的那一刻起算，事件页的标题写的就是它；写到失败多少时用这个数，不写得比它重）", percentText(*pct))
}

func percentText(v float64) string { return strconv.FormatFloat(v, 'f', oneDecimalBelow(v, 10), 64) }

// oneDecimalBelow 比 limit 小的留一位小数
func oneDecimalBelow(v, limit float64) int {
	if v < limit {
		return 1
	}
	return 0
}

// refineExtent 「全部还是一部分」：枚举，必填
func refineExtent(s *jsonschema.Schema) {
	s.Properties[fieldFailureExtent].Enum = []any{extentAll, extentSome, extentNone}
}

// checkExtent 说的与实际失败的比例对不上就退回，连同要改的几处一起说；不知道失败几成的不核对
func checkExtent(l *issueList, said string, pct *float64) {
	if pct == nil {
		return
	}
	bad := func(detail string) { l.add(SectionExtent, fieldFailureExtent, toolkit.IssueInvalidValue, detail, said) }
	actual := percentText(*pct) + "%"
	switch {
	case said == extentAll && *pct < allFailingFrom:
		bad(fmt.Sprintf("实际有 %s 的请求失败，是一部分，不是每个都失败：改成 %s，总结、原因与依据里说到失败多少的地方一起改成这个比例", actual, extentSome))
	case said == extentSome && *pct >= someFailingUpTo:
		bad(fmt.Sprintf("实际有 %s 的请求失败，几乎每个都失败：改成 %s，正文里说到失败多少的地方一起改", actual, extentAll))
	case said == extentNone && *pct >= 1:
		bad(fmt.Sprintf("这起事件里有 %s 的请求失败：改成 %s 或 %s，正文里写上这个比例", actual, extentSome, extentAll))
	}
}
