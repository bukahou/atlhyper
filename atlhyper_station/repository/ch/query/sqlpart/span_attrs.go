package sqlpart

import (
	"strings"

	"AtlHyper/model/apm"
)

// SQLString ClickHouse 字符串字面量（转义反斜杠与单引号）
func SQLString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// SpanAttrExpr 一个属性的取值：先新后旧，第一个非空的（apm.SpanAttr.From 的 SQL 写法）
func SpanAttrExpr(a apm.SpanAttr) string {
	return mapAttrExpr("SpanAttributes", a)
}

// LogAttrExpr 日志属性（LogAttributes）里的一个属性：与 SpanAttrExpr 同样先新后旧
func LogAttrExpr(a apm.SpanAttr) string {
	return mapAttrExpr("LogAttributes", a)
}

func mapAttrExpr(column string, a apm.SpanAttr) string {
	names := a.Names()
	col := func(n string) string { return column + "[" + SQLString(n) + "]" }
	expr := col(names[len(names)-1])
	for i := len(names) - 2; i >= 0; i-- {
		expr = "if(" + col(names[i]) + " != '', " + col(names[i]) + ", " + expr + ")"
	}
	return expr
}

func Placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// SpanAttr SpanAttributes 里某个约定属性（键都是 apm 里登记的常量，不来自请求）
func SpanAttr(key string) string { return "SpanAttributes['" + key + "']" }
