package spell

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

// line 每分钟 n 个请求，各分钟失败几个
func line(n float64, failed ...float64) []Minute {
	out := make([]Minute, len(failed))
	for i, k := range failed {
		from := start.Add(time.Duration(i) * time.Minute)
		out[i] = Minute{From: from, To: from.Add(time.Minute), Weight: Share(n, k, 0.002, 0.05)}
	}
	return out
}

func text(s Spells) string {
	var parts []string
	for _, b := range s.Bad {
		parts = append(parts, fmt.Sprintf("%d-%d", int(b.From.Sub(start).Minutes()), int(b.To.Sub(start).Minutes())))
	}
	if s.Going {
		parts = append(parts, "还坏着")
	}
	return strings.Join(parts, " ")
}

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		name    string
		minutes []Minute
		want    string
	}{
		{"一直好着", line(60, 0, 0, 1, 0, 0, 0), ""},
		{"第三分钟起坏，还没好", line(60, 0, 0, 12, 14, 9), "2-5 还坏着"},
		{"坏了三分钟就好了", line(60, 0, 0, 12, 14, 9, 0, 0, 0), "2-5"},
		{"中间一分钟碰巧没失败，还是一段", line(60, 0, 12, 14, 0, 9, 11, 0, 0, 0), "1-6"},
		{"中间好了三分钟，是两段", line(60, 0, 12, 14, 0, 0, 0, 9, 11, 0, 0, 0), "1-3 6-8"},
		{"请求少：一分钟里失败一个，说明不了什么", line(3, 0, 0, 1, 0, 0, 0), ""},
		{"请求少：好了三分钟还说不准，仍算坏着", line(3, 0, 0, 2, 1, 2, 0, 0, 0), "2-8 还坏着"},
		{"一上来就是坏的", line(60, 12, 14, 0, 0), "0-2"},
		{"没有数", nil, ""},
	} {
		if got := text(Split(c.minutes)); got != c.want {
			t.Errorf("%s：%q，应为 %q", c.name, got, c.want)
		}
	}
	// 没有请求的分钟说明不了什么：跟着前后
	gap := line(60, 0, 12, 14, 0, 0, 9, 11)
	gap[3].Weight, gap[4].Weight = 0, 0
	if got := text(Split(gap)); got != "1-7 还坏着" {
		t.Errorf("中间两分钟没有请求：%q", got)
	}
}

// 越往后越肯定：刚好了一分钟与好了五分钟
func TestSplit_SureGrows(t *testing.T) {
	early, later := Split(line(60, 0, 12, 14, 0)), Split(line(60, 0, 12, 14, 0, 0, 0, 0, 0))
	if later.Going || later.Sure <= early.Sure && !early.Going {
		t.Errorf("好了一分钟 %+v，好了五分钟 %+v", early, later)
	}
}

// 平时的小毛病里碰巧看出「坏着」的很少：一天里每分钟都看一次
func TestSplit_RarelyByChance(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, n := range []float64{4, 30, 300} {
		bad := 0
		for range 200 {
			failed := make([]float64, 60)
			for i := range failed {
				for range int(n) {
					if rng.Float64() < 0.002 {
						failed[i]++
					}
				}
			}
			bad += len(Split(line(n, failed...)).Bad)
		}
		if bad > 4 {
			t.Errorf("每分钟 %.0f 个请求：两百个小时里碰巧看出 %d 段", n, bad)
		}
	}
}

func TestFewer(t *testing.T) {
	if w := Fewer(0, 30, 0.4); w <= 3 {
		t.Errorf("该来 30 个一个都没来：%v", w)
	}
	if w := Fewer(28, 30, 0.4); w >= -3 {
		t.Errorf("照常来：%v", w)
	}
}
