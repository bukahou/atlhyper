package source

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/datagap/whileblind"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// missed.go 监控数据断着的那一段里坏过又好了的：不另发，补在「监控数据又有了」那一条里。
// 断着时攒下的数回来之后要一会儿才补齐：隔一会儿看两次，查得到的请求一样多了才下结论；到时候还没补齐的不写，不让那一条晚太多

const (
	// missedEvery 两次之间隔这么久；missedAhead 赶在那一条该发之前开始看，正好那时看完两次
	missedEvery = time.Minute
	missedAhead = 2 * time.Minute
	// missedWait 那一条最多为它晚这么久
	missedWait = 5 * time.Minute
	// missedTimeout 查一次的时限
	missedTimeout = 15 * time.Second
)

// MissedReader 断着的那一段里坏过又好了的（whileblind.Reader 满足）；时刻都照集群的钟
type MissedReader interface {
	Look(ctx context.Context, clusterID string, from, back time.Time, before int64) (whileblind.Seen, error)
}

// missedLook 一个集群看到哪了
type missedLook struct {
	at       time.Time
	requests int64 // 上一次看到多少个请求；没看过、没看成为 -1
	done     bool
	said     []aiops.MissedTrouble
}

// lookBack 该看的时候看一次。steady 离该发那一条还有多久（负的是还没到）；told = 看完了，或不再等
func (s *TelemetryGapSource) lookBack(clusterID string, state telemetrygap.State, from, now time.Time, steady time.Duration, firing []*database.NotifyAlert) (missed []aiops.MissedTrouble, told bool) {
	if s.config.Missed == nil || from.IsZero() {
		return nil, true
	}
	if steady < -missedAhead {
		return nil, false
	}
	look := s.missed[clusterID]
	if look == nil {
		look = &missedLook{requests: -1}
		s.missed[clusterID] = look
	}
	if !look.done && now.Sub(look.at) >= missedEvery {
		look.at = now
		ctx, cancel := context.WithTimeout(context.Background(), missedTimeout)
		seen, err := s.config.Missed.Look(ctx, clusterID, state.There(from), state.There(state.Since), look.requests)
		cancel()
		switch {
		case err != nil:
			look.requests = -1
			log.Warn("回头看监控数据断着的那一段没看成", "cluster", clusterID, "err", err)
		case seen.Settled:
			look.done, look.said = true, notTold(seen.Troubles, clusterID, firing)
		default:
			look.requests = seen.Requests
		}
	}
	return look.said, look.done || steady >= missedWait
}

// notTold 去掉已经有自己的通知在持续的：好了由那一条说
func notTold(troubles []aiops.MissedTrouble, clusterID string, firing []*database.NotifyAlert) []aiops.MissedTrouble {
	return slices.DeleteFunc(slices.Clone(troubles), func(m aiops.MissedTrouble) bool {
		return slices.ContainsFunc(firing, func(row *database.NotifyAlert) bool {
			return row.ClusterID == clusterID && row.Labels[alert.LabelSubject] != "" && aiops.AppKey(row.Labels[alert.LabelSubject]) == aiops.AppKey(m.Subject)
		})
	})
}
