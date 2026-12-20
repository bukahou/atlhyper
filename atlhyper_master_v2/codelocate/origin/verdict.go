package origin

import (
	"slices"
	"time"
)

// 结论码
const (
	VerdictIntroduced  = "introduced"  // 新引入：改这几行的提交上线之后，这种错误才第一次出现
	VerdictPreexisting = "preexisting" // 旧问题：这种错误在改动上线之前就有，或这几行在有记录之前就没再改过
	VerdictUnknown     = "unknown"     // 判断不了（原因见 reasons）
)

// 原因码（页面按码出文字）
const (
	ReasonErrorBeforeChange               = "error_before_change"                 // 这种错误第一次出现早于改动上线
	ReasonCodeUnchangedSinceBeforeHistory = "code_unchanged_since_before_history" // 这几行在有记录的最早一次发布之前就是这样，错误出现在记录之内
	ReasonLocationNotPrecise              = "location_not_precise"                // 只有候选或只到函数，不做判断（定位整个失败时不用它，原因照定位的码写）
	ReasonRevisionUnknown                 = "revision_unknown"                    // 不知道出错的 Pod 跑的是哪个提交
	ReasonBlameFailed                     = "blame_failed"                        // 按行追溯没成功
	ReasonNoHistory                       = "no_history"                          // 没有这个工作负载的版本历史
	ReasonChangeNotLive                   = "change_not_live"                     // 有记录的发布都不包含这个改动
	ReasonHistoryTooShort                 = "history_too_short"                   // 这几行与这种错误都早于有记录的最早一次发布
	ReasonFirstSeenUnknown                = "first_seen_unknown"                  // 不知道这种错误第一次出现在什么时候
	ReasonErrorGroupTooOld                = "error_group_too_old"                 // 这种错误比保留期还老，第一次出现只知道「早于」
	ReasonGitHubRateLimited               = "github_rate_limited"                 // GitHub 限流中
	ReasonGitHubFailed                    = "github_failed"                       // 调 GitHub 没成功
	ReasonCallBudgetExhausted             = "call_budget_exhausted"               // 这一次打开调 GitHub 的次数用完了
)

// Input 判断要的几样（调用方取好）
type Input struct {
	// Precise 主位置精确到行（调用栈、日志或段上带行号的源码位置）；候选与只到函数的为 false
	Precise bool
	// NotLocated 连候选也没有（定位整个失败）；LocateReasons 是定位给的原因码（model.CodeLoc*，如没有代码来源、仓库读不了、没有样例）
	NotLocated    bool
	LocateReasons []string
	// RevisionUnknown 认不出出错的样例跑的是哪个提交，位置是按服务现在线上的提交对的（行号与按行追溯都可能不是出错时的）
	RevisionUnknown bool
	// Change 改这几行的提交；没取到时为 nil，ChangeReason 写原因
	Change       *Change
	ChangeReason string
	// Live 改动随哪次发布上线；没取到时为 nil，LiveReason 写原因
	Live       *LiveResult
	LiveReason string
	// FirstSeen 这种错误第一次出现；FirstSeenFloor = 比保留期还老（真正的第一次只会更早）
	FirstSeen      time.Time
	FirstSeenFloor bool
}

// Verdict 结论与原因
type Verdict struct {
	Verdict string
	Reasons []string
}

func unknown(reason string) Verdict {
	return Verdict{Verdict: VerdictUnknown, Reasons: []string{reason}}
}

func or(reason, fallback string) string {
	if reason != "" {
		return reason
	}
	return fallback
}

// Decide 新引入还是旧问题（不设时限：上线之后第一次出现就算新引入，隔了多久由页面写出来）
func Decide(in Input) Verdict {
	switch {
	case !in.Precise && in.NotLocated && len(in.LocateReasons) > 0:
		return Verdict{Verdict: VerdictUnknown, Reasons: slices.Clone(in.LocateReasons)} // 定位不到：原因照定位的写
	case !in.Precise:
		return unknown(ReasonLocationNotPrecise)
	case in.RevisionUnknown:
		return unknown(ReasonRevisionUnknown)
	case in.Change == nil:
		return unknown(or(in.ChangeReason, ReasonBlameFailed))
	case in.FirstSeen.IsZero():
		return unknown(ReasonFirstSeenUnknown)
	case in.Live == nil:
		return unknown(or(in.LiveReason, ReasonNoHistory))
	}
	switch in.Live.Basis {
	case LiveHistory:
		if in.FirstSeen.Before(in.Live.At) {
			return Verdict{Verdict: VerdictPreexisting, Reasons: []string{ReasonErrorBeforeChange}}
		}
		if in.FirstSeenFloor {
			return unknown(ReasonErrorGroupTooOld) // 真正的第一次出现可能早于上线
		}
		return Verdict{Verdict: VerdictIntroduced, Reasons: []string{}}
	case LiveBeforeHistory:
		if in.FirstSeenFloor || in.FirstSeen.Before(in.Live.HistoryFrom) {
			return unknown(ReasonHistoryTooShort)
		}
		return Verdict{Verdict: VerdictPreexisting, Reasons: []string{ReasonCodeUnchangedSinceBeforeHistory}}
	default:
		return unknown(ReasonChangeNotLive)
	}
}
