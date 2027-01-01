package portable

import "testing"

// 库里的比较与程序里的 severity.Rank 是同一张表
func TestSeverityRank(t *testing.T) {
	want := "CASE severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END"
	if got := SeverityRank("severity"); got != want {
		t.Errorf("SeverityRank =\n%s\nwant\n%s", got, want)
	}
}
