package query

import (
	"strings"

	"AtlHyper/model/apm"
)

// sqlString ClickHouse 字符串字面量（转义反斜杠与单引号）
func sqlString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// spanAttrExpr 一个属性的取值：先新后旧，第一个非空的（apm.SpanAttr.From 的 SQL 写法）
func spanAttrExpr(a apm.SpanAttr) string {
	return mapAttrExpr("SpanAttributes", a)
}

// logAttrExpr 日志属性（LogAttributes）里的一个属性：与 spanAttrExpr 同样先新后旧
func logAttrExpr(a apm.SpanAttr) string {
	return mapAttrExpr("LogAttributes", a)
}

func mapAttrExpr(column string, a apm.SpanAttr) string {
	names := a.Names()
	col := func(n string) string { return column + "[" + sqlString(n) + "]" }
	expr := col(names[len(names)-1])
	for i := len(names) - 2; i >= 0; i-- {
		expr = "if(" + col(names[i]) + " != '', " + col(names[i]) + ", " + expr + ")"
	}
	return expr
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// spanAttr SpanAttributes 里某个约定属性（键都是 apm 里登记的常量，不来自请求）
func spanAttr(key string) string { return "SpanAttributes['" + key + "']" }
