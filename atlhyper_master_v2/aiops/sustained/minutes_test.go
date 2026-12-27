package sustained

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

var minuteBase = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

// perMinute 从第 from 分钟起各分钟 n 个请求、各失败几个
func perMinute(from int, n int64, failed ...int64) []apm.MinuteStats {
	out := make([]apm.MinuteStats, len(failed))
	for i, k := range failed {
		out[i] = apm.MinuteStats{Start: minuteBase.Add(time.Duration(from+i) * time.Minute).Unix(), Count: n, Errors: k}
	}
	return out
}

func minuteAt(m float64) time.Time {
	return minuteBase.Add(time.Duration(m * float64(time.Minute)))
}

// 一份份接起来：移出窗口的留着原来的数，晚到的补上，太早的丢掉；两边的钟差着的换成主控的
func TestMinuteLine_Take(t *testing.T) {
	var l minuteLine
	l.take(perMinute(0, 60, 0, 0, 1), minuteAt(2.5), 0, minuteCover{}, nil)
	if !l[2].to.Equal(minuteAt(2.5)) {
		t.Errorf("最近的一分钟还没过完，到 %v", l[2].to)
	}
	part := perMinute(0, 20, 0) // 第 0 分钟移出了一半
	l.take(append(part, perMinute(1, 70, 0, 2, 3)...), minuteAt(4), 0, minuteCover{}, nil)
	if len(l) != 4 || l[0].Count != 60 || l[1].Count != 70 || l[2].Errors != 2 || !l[2].to.Equal(minuteAt(3)) {
		t.Errorf("接起来：%+v", l)
	}
	if got := l.since(minuteAt(2)).reading(minuteAt(4)); got.n != 140 || got.errs != 5 {
		t.Errorf("第 2 分钟起合起来：%v 个、%v 个失败", got.n, got.errs)
	}
	l.take(perMinute(200, 60, 0), minuteAt(201), 0, minuteCover{}, nil)
	if len(l) != 1 {
		t.Errorf("两小时之前的该丢掉：还剩 %d 分钟", len(l))
	}
	var shifted minuteLine
	shifted.take(perMinute(0, 60, 0), minuteAt(1).Add(3*time.Minute), 3*time.Minute, minuteCover{}, nil)
	if !shifted[0].from.Equal(minuteAt(3)) {
		t.Errorf("集群的钟慢三分钟：%v", shifted[0].from)
	}
}

// 真的从哪一分钟坏起、好没好：中间好了不到五分钟的算同一次；请求少的好了要多看几分钟；请求少了的没有请求的分钟也算数
func TestLookOf(t *testing.T) {
	for _, c := range []struct {
		name        string
		m           measure
		minutes     []apm.MinuteStats
		upTo        float64
		from, to    float64 // 都是 -1 = 没坏过
		going, sure bool
	}{
		{"坏着", errorMeasure(0.002, 0.3), perMinute(0, 60, 0, 0, 0, 20, 18, 22), 6, 3, 6, true, false},
		{"好了两分钟", errorMeasure(0.002, 0.3), perMinute(0, 60, 0, 0, 0, 20, 18, 22, 0, 0), 8, 3, 6, false, true},
		{"中间好了三分钟又坏", errorMeasure(0.002, 0.3), perMinute(0, 60, 0, 20, 18, 0, 0, 0, 22, 19), 8, 1, 8, true, false},
		{"好了六分钟又坏，是另一次", errorMeasure(0.002, 0.3), perMinute(0, 60, 0, 20, 18, 0, 0, 0, 0, 0, 0, 22, 19), 11, 9, 11, true, false},
		{"请求少，好了三分钟说不准", errorMeasure(0.002, 0.6), perMinute(0, 3, 0, 0, 2, 2, 1, 0, 0, 0), 8, 2, 8, true, false},
		{"请求少，好了十五分钟", errorMeasure(0.002, 0.6), perMinute(0, 3, 0, 0, 2, 2, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0), 20, 2, 5, false, true},
		{"一直好着", errorMeasure(0.002, 0.1), perMinute(0, 60, 0, 0, 1, 0, 0, 0), 6, -1, -1, false, true},
		{"请求没了", fewerMeasure(1), perMinute(0, 60, 0, 0, 0), 6, 3, 6, true, false},
		{"错误日志多了", moreLogsMeasure(0, 0.5), perMinute(2, 30, 0, 0), 7, 2, 4, false, true},
	} {
		cl, tr := &clusterTrack{}, &track{}
		line, _ := cl.lineOf(tr, c.m.kind)
		line.take(c.minutes, minuteAt(c.upTo), 0, minuteCover{}, nil)
		cover := minuteCover{from: minuteAt(0), to: minuteAt(c.upTo)}
		cl.minuteCover, cl.logCover = cover, cover
		look, ok := lookOf(cl.spells(tr, c.m, minuteAt(0)))
		if c.from < 0 {
			if ok {
				t.Errorf("%s：看出 %v 到 %v", c.name, look.From, look.To)
			}
			continue
		}
		if !ok || !look.From.Equal(minuteAt(c.from)) || !look.To.Equal(minuteAt(c.to)) || look.Going != c.going || !c.going && look.Settled != c.sure {
			t.Errorf("%s：%v 到 %v，还坏着 %v、肯定好了 %v", c.name, look.From.Format("15:04"), look.To.Format("15:04"), look.Going, look.Settled)
		}
	}
}
