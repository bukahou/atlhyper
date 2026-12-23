package norace

import "testing"

var withoutRace = Register("TestRerun")

// 另起的那一次不带竞态检测：它自己再问时是 false，不会一层层套下去
func TestRerun(t *testing.T) {
	if withoutRace.Rerun(t, "TestRerun") != Enabled {
		t.Error("只有带着竞态检测时才另起")
	}
}
