package norace

import "testing"

var withoutRace = Register("TestRerun")

// 另起的那一次不带竞态检测：它自己再问时是 false，不会一层层套下去
func TestRerun(t *testing.T) {
	if withoutRace.Rerun(t, "TestRerun") != Enabled {
		t.Error("只有带着竞态检测时才另起")
	}
}

// 带 -short 时跳过，不带时照常往下走
func TestRerun_ShortSkips(t *testing.T) {
	went := false
	t.Run("inner", func(t *testing.T) {
		if Enabled && !testing.Short() {
			went = true // 会另起一次，上面那个测试管
			return
		}
		withoutRace.Rerun(t, "TestRerun")
		went = true
	})
	if went == testing.Short() {
		t.Errorf("-short = %v 时往下走了 = %v", testing.Short(), went)
	}
}

// 另起的那一次真的跑了登记过的，过了的记下来
func TestRun_RecordsPassed(t *testing.T) {
	r := Register("TestRerun", "TestNoSuchTest")
	if r.run(); !r.passed["TestRerun"] || r.passed["TestNoSuchTest"] {
		t.Errorf("记下来的 = %v\n%s", r.passed, r.output)
	}
}
