// 事件的严重度在库里怎么比先后
package portable

import (
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/severity"
)

// SeverityRank 把 SQL 表达式（列名或占位符）映射为与 severity.Rank 相同的档位，供「只升不降」的更新在库里比较
func SeverityRank(expr string) string {
	ascending := severity.Ascending()
	var b strings.Builder
	b.WriteString("CASE ")
	b.WriteString(expr)
	for i := len(ascending) - 1; i >= 0; i-- {
		b.WriteString(" WHEN '")
		b.WriteString(ascending[i])
		b.WriteString("' THEN ")
		b.WriteString(strconv.Itoa(i + 1))
	}
	b.WriteString(" ELSE 0 END")
	return b.String()
}
