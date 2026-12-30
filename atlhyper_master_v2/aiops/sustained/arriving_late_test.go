package sustained

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// lateLine 每半分钟一份「最近 15 分钟」放 passed 这么久：每分钟 full 个请求，其中 share 这一部分晚 behind 才查得到（钟慢这么多的节点上的）；
// drop 之后真的只剩两成（0 = 一直没少）。返回放完时的那一个服务
func lateLine(passed, behind time.Duration, full int64, share float64, drop time.Duration) (*track, time.Time) {
	t, cover, begin := &track{}, minuteCover{}, time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	at := begin
	for ; !at.After(begin.Add(passed)); at = at.Add(30 * time.Second) {
		var list []apm.MinuteStats
		for m := at.Truncate(time.Minute).Add(-14 * time.Minute); !m.After(at); m = m.Add(time.Minute) {
			if m.Before(begin) {
				continue
			}
			count := func(part float64, until time.Time) float64 { // 这一分钟里到 until 为止写下的
				seen := min(max(until.Sub(m), 0), time.Minute)
				n := float64(full) * part * seen.Minutes()
				if drop > 0 && !m.Before(begin.Add(drop)) {
					n *= 0.2
				}
				return n
			}
			if n := int64(count(1-share, at) + count(share, at.Add(-behind))); n > 0 {
				list = append(list, apm.MinuteStats{Start: m.Unix(), Count: n})
			}
		}
		t.minutes.take(list, at, 0, cover, &t.late)
		cover.extend(at, apm.SnapshotWindow)
		t.ring.push(reading{at: at, n: float64(full) * 15})
	}
	return t, at.Add(-30 * time.Second)
}

// 五个副本里四个在钟慢四分钟的节点上：最近几分钟只看得到两成，要看到齐了的那几分钟；真的少了照样看得出，只是晚几分钟。
// 都按时到的、只是晚二十几秒的，照旧看最近的
func TestLateArrivals(t *testing.T) {
	for _, c := range []struct {
		name         string
		behind       time.Duration
		share        float64
		full         int64
		drop         time.Duration
		late         time.Duration // 看多久以前的
		from, to     float64       // 每分钟几个
		onlySettledM bool
	}{
		{"都按时到", 0, 0, 600, 0, 0, 540, 620, false},
		{"晚二十五秒", 25 * time.Second, 1, 600, 0, 0, 500, 620, false},
		{"四成五的钟慢四分钟", 4 * time.Minute, 0.8, 600, 0, 4 * time.Minute, 590, 610, true},
		{"整个服务都在钟慢六分钟的节点上", 6 * time.Minute, 1, 600, 0, 6 * time.Minute, 590, 610, true},
		{"请求少的", 4 * time.Minute, 0.8, 20, 0, 4 * time.Minute, 18, 21, true},
		{"钟慢四分钟，二十分钟前真的只剩两成", 4 * time.Minute, 0.8, 600, 40 * time.Minute, 4 * time.Minute, 110, 130, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, at := lateLine(time.Hour, c.behind, c.full, c.share, c.drop)
			late := tr.lateBy(at)
			if c.onlySettledM && (late < c.late || late > c.late+2*time.Minute) || !c.onlySettledM && late != 0 {
				t.Errorf("晚 %v 才到齐", late)
			}
			if got := tr.settledRate(at) * 60; got < c.from || got > c.to {
				t.Errorf("每分钟 %.0f 个", got)
			}
		})
	}
}

// 钟对好了：一刻钟之后照旧看最近的
func TestLateArrivals_Forgotten(t *testing.T) {
	l := lateness{}
	at := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	l.note(20, 100, 4*time.Minute, at)
	if tr := (&track{late: l}); tr.lateBy(at.Add(10*time.Minute)) == 0 || tr.lateBy(at.Add(16*time.Minute)) != 0 {
		t.Errorf("得 %v、%v", tr.lateBy(at.Add(10*time.Minute)), tr.lateBy(at.Add(16*time.Minute)))
	}
}

// 漏看了一次：上一份看到这一分钟时它才过完十秒，采集器手里还攒着最后十几秒的，后来补齐是正常的。
// 上一份已经过完了 40 秒、后来又多出来的才算晚到
func TestLateArrivals_MissedReading(t *testing.T) {
	minuteFrom := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	over := minuteFrom.Add(time.Minute)
	seen := func(count int64) []apm.MinuteStats {
		return []apm.MinuteStats{{Start: minuteFrom.Unix(), Count: count}}
	}
	for _, c := range []struct {
		first time.Duration // 上一份在它过完多久之后
		late  bool
	}{{10 * time.Second, false}, {40 * time.Second, true}} {
		tr, cover := &track{}, minuteCover{}
		cover.extend(minuteFrom, apm.SnapshotWindow)
		for _, one := range []struct {
			at    time.Time
			count int64
		}{{over.Add(c.first), 420}, {over.Add(c.first + 90*time.Second), 600}} {
			tr.minutes.take(seen(one.count), one.at, 0, cover, &tr.late)
			cover.extend(one.at, apm.SnapshotWindow)
		}
		if got := tr.lateBy(over.Add(2*time.Minute)) > 0; got != c.late {
			t.Errorf("过完 %v 时看过一次：算晚到 = %v，要 %v", c.first, got, c.late)
		}
	}
}
