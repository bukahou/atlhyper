package sqlpart

import "AtlHyper/model/apm"

// span_weight.go 应用只送一部分链路时，每秒次数、给人看的个数按采样的比例乘回去；错误率、耗时不用乘。
//
// 「够不够多、是不是碰巧」要看真正收到几个，所以两样都查：count() 是收到的，EstimatedCount 是估计一共的。

// spanWeightExpr 一段抵几个请求。alias 是 JOIN 里的表别名，单表查询传空串
func spanWeightExpr(alias string) string {
	column := "TraceState"
	if alias != "" {
		column = alias + "." + column
	}
	return apm.SQLSpanWeight(column)
}

// EstimatedCount 估计一共几个请求（浮点）；没有采样时就是 count()
func EstimatedCount(alias string) string { return "sum(" + spanWeightExpr(alias) + ")" }

// EstimatedRows 估计一共几个，凑成整数：给只拿来显示的个数用
func EstimatedRows() string { return "toUInt64(round(" + EstimatedCount("") + "))" }

// EstimatedRowsIf 满足条件的估计一共几个，凑成整数
func EstimatedRowsIf(cond string) string {
	return "toUInt64(round(sumIf(" + spanWeightExpr("") + ", " + cond + ")))"
}
