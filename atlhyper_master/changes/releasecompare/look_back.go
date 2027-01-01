package releasecompare

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// look_back.go 没说出什么就被后一版顶掉的，后一版看过之后回头看

// quickFix 没到 VerdictMinDuration 就退回去了的，至少在这么久以上才回头判它：再短的只有换版那几分钟
const quickFix = 5 * time.Minute

// lookBack 没说出什么就被后一版顶掉的，后一版看过之后回头看它一次：
//   - 没来得及看，后一版说发布前就在变差、之后没有更差：坏多半是这一版带来的，看到后一版看到的那一刻为止
//   - 没来得及看，或没换完、分不出是换版时的事，后一版说发布前就在变差、之后好了（退回了上一版、改好了）：只看它自己在的那一段，
//     什么时候换完的不再等（swapUnknown）；坏过的记下来，已经好了
func (r *followedRelease) lookBack(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, now time.Time) (done bool, err error) {
	if !r.check.Final || r.check.LookedBack || r.check.Judged && !r.unsettled() {
		return false, nil
	}
	n := r.next
	for n != nil && n.check.Final && !n.check.Judged {
		n = n.next
	}
	if n == nil || !n.check.Judged {
		return false, nil
	}
	was := r.check
	for _, s := range n.check.Services {
		switch s.Compare.Verdict.Status {
		case model.ReleaseVerdictAlready:
			end, err := time.Parse(time.RFC3339, s.Compare.After.To)
			if err != nil || was.Judged {
				return false, nil
			}
			done, err = r.judge(ctx, snap, stats, look{span{r.at, end}, VerdictMinDuration, true}, now)
			r.check.LookedBack = err == nil
			return done, err
		case model.ReleaseVerdictBetter:
			if r.next.at.Sub(r.at) < quickFix {
				return false, nil
			}
			r.check.Swapping = false
			if _, err = r.judge(ctx, snap, stats, look{span{r.at, r.next.at}, quickFix, true}, now); err != nil {
				r.check = was
				return false, err
			}
			if !r.fixedAt(n.at) { // 没看出它坏过：照原来的写，不说它没有变差
				r.check = was
			}
			r.check.LookedBack = true
			return true, nil
		}
	}
	return false, nil
}

// unsettled 看着变差、没换完就又发了一版，说不出是不是新版的事
func (r *followedRelease) unsettled() bool {
	return slices.ContainsFunc(r.check.Services, func(s model.CheckedService) bool {
		state, _ := stateOf(&r.check, s)
		return state == model.ReleaseFewAfterSwitch
	})
}

// fixedAt 判成变差了的几个记下从这一刻起好了；一个都没有为 false
func (r *followedRelease) fixedAt(at time.Time) (worse bool) {
	for i := range r.check.Services {
		if s := &r.check.Services[i]; wasWorse(s) {
			worse, s.Now, s.RecoveredAt = true, model.ReleaseRecovered, at.Format(time.RFC3339)
		}
	}
	return worse
}
