package query

import "testing"

// 「以前出过类似的」写一般持续多久（中位数）与最长：一起很长的不把一般值拉高；只有 1 起不写中位数；2 起取两者之间
func TestDurationSpread(t *testing.T) {
	cases := []struct {
		name       string
		in         []int64
		wantMedian *int64
		wantMax    int64
	}{
		{"没有", nil, nil, 0},
		{"1 起", []int64{900}, nil, 900},
		{"2 起", []int64{600, 1200}, ptr64(900), 1200},
		{"有离群的长值", []int64{1500, 540, 19 * 3600, 1620, 600, 1200}, ptr64(1350), 19 * 3600},
		{"奇数", []int64{300, 100, 200}, ptr64(200), 300},
	}
	for _, c := range cases {
		median, longest := durationSpread(c.in)
		if (median == nil) != (c.wantMedian == nil) || (median != nil && *median != *c.wantMedian) || longest != c.wantMax {
			t.Errorf("%s：中位数 %v 最长 %d，应为 %v / %d", c.name, spreadValue(median), longest, spreadValue(c.wantMedian), c.wantMax)
		}
	}
}

func ptr64(v int64) *int64 { return &v }

func spreadValue(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
