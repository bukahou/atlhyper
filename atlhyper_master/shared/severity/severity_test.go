package severity

import "testing"

func TestRank(t *testing.T) {
	if !(Rank(Low) < Rank(Medium) && Rank(Medium) < Rank(High) && Rank(High) < Rank(Critical)) {
		t.Fatal("档位应从 low 到 critical 递增")
	}
	if Rank("bogus") != 0 || Rank("") != 0 {
		t.Error("不认识的取值档位应为 0")
	}
	if !AtLeast(High, Medium) || AtLeast(Low, High) || !AtLeast(Low, "") {
		t.Error("AtLeast 结果不对")
	}
}

// 给出去的是一份拷贝：改了它不影响档位
func TestAscending(t *testing.T) {
	levels := Ascending()
	for i, level := range levels {
		if Rank(level) != i+1 {
			t.Errorf("%s 在第 %d 个，档位却是 %d", level, i+1, Rank(level))
		}
	}
	levels[0] = Critical
	if Rank(Low) != 1 {
		t.Error("改了拿到的那份，档位跟着变了")
	}
}
