package portable

import "testing"

// 读不出来的一列：结果恒非 nil、说得出没读出来，日志里记下是哪一行哪一列；空的一份、null 都读得出来
func TestListColumn(t *testing.T) {
	for _, c := range []struct {
		name, text string
		ok         bool
		rows       int
	}{
		{"有", `["low","high"]`, true, 2},
		{"空的", `[]`, true, 0},
		{"null", `null`, true, 0},
		{"断了一截", `["lo`, false, 0},
		{"不是列表", `{"a":1}`, false, 0},
	} {
		column := jsonColumn{"ai_providers", c.name, "roles"}
		list, ok := listColumn[string](column, c.text)
		if list == nil || len(list) != c.rows || ok != c.ok {
			t.Errorf("%s：%v %v，要 %d 个、%v", c.name, list, ok, c.rows, c.ok)
		}
		if _, noted := unreadableNoted.Load("ai_providers/" + c.name + "/roles"); noted == c.ok {
			t.Errorf("%s：记没记日志 %v", c.name, noted)
		}
	}
}
