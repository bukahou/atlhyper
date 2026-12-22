package codelocate

import (
	"context"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/codeframe"
	"AtlHyper/atlhyper_master_v2/codelocate/origin"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// sameMomentWithin 这一回开始与第一次出错差在这么多以内就是同一个时刻（第一回），不另列
const sameMomentWithin = time.Minute

// lateIntroducedAfter 上线之后过了这么久才第一次出错，就不当成刚发布的问题写（新旧判断本身不设时限）
const lateIntroducedAfter = 7 * 24 * time.Hour

// summarize 页面要的归纳：调用经过的主次、结论一句是哪一种、来龙去脉的几个时刻。只看已经算好的定位与新旧判断，不调 GitHub
func summarize(v *model.ErrorCodeView, episode, now time.Time) {
	at := -1
	if v.Primary != nil {
		at = v.Primary.FrameIndex
	}
	classes := make([]codeframe.Class, len(v.Frames))
	for i, f := range v.Frames {
		classes[i] = codeframe.Class(f.Class)
	}
	v.CallPath = codeframe.SplitCallPath(classes, at)
	v.Headline = headlineOf(v, now)
	v.Timeline = timelineOf(v.Origin, episode)
}

func headlineOf(v *model.ErrorCodeView, now time.Time) model.ErrorCodeHeadline {
	if v.Primary == nil {
		return model.ErrorCodeHeadline{Kind: model.CodeHeadNotLocated, Fix: fixOf(v.Reasons)}
	}
	h := model.ErrorCodeHeadline{Kind: model.CodeHeadUndecided}
	switch v.Origin.Verdict {
	case origin.VerdictIntroduced:
		h.Kind = model.CodeHeadIntroduced
		if g := v.Origin.GapSeconds; g != nil && time.Duration(*g)*time.Second > lateIntroducedAfter {
			h.Kind = model.CodeHeadIntroducedLate
		}
	case origin.VerdictPreexisting:
		h.Kind = model.CodeHeadErrorBeforeChange
		if slices.Contains(v.Origin.Reasons, origin.ReasonCodeUnchangedSinceBeforeHistory) {
			h.Kind = model.CodeHeadCodeUnchanged
		}
		if c := v.Origin.LastChange; c != nil {
			if t, err := time.Parse(time.RFC3339, c.At); err == nil && now.After(t) {
				s := int64(now.Sub(t) / time.Second)
				h.UnchangedSeconds = &s
			}
		}
	}
	return h
}

// fixes 没定位到的原因 → 怎么才能有，按先后取第一个对上的（前面的不解决，后面的做了也没用）
var fixes = []struct {
	fix     string
	reasons []string
}{
	{model.CodeFixPickRange, []string{model.CodeLocNoSamples}},
	{model.CodeFixRegisterSource, []string{model.CodeLocNoCodeSource}},
	{model.CodeFixAllowRepo, []string{model.CodeLocRepoNotReadable}},
	{model.CodeFixLabelImage, []string{model.CodeLocRevisionUnknown}},
	{model.CodeFixRetryLater, []string{model.CodeLocSearchRateLimited, model.CodeLocGitHubRateLimited, model.CodeLocGitHubFailed, model.CodeLocCallBudgetExceeded}},
	{model.CodeFixRecordException, []string{model.CodeLocNoStack}},
	{model.CodeFixStackFormat, []string{model.CodeLocStackUnrecognized}},
}

func fixOf(reasons []string) string {
	for _, f := range fixes {
		for _, r := range f.reasons {
			if slices.Contains(reasons, r) {
				return f.fix
			}
		}
	}
	return model.CodeFixNone
}

// OriginMoments 写那几行的提交、上线、第一次出现（事件的调查结果用，与错误页的来龙去脉同一套判断）
func OriginMoments(o model.CodeOrigin) []model.ErrorCodeMoment { return timelineOf(o, time.Time{}) }

// timelineOf 来龙去脉的几个时刻，按先后排（先后顺序就是新旧判断的依据）；不知道的不列。episode 是这一回开始的时刻（零值 = 没有记下的回合）
func timelineOf(o model.CodeOrigin, episode time.Time) []model.ErrorCodeMoment {
	out := []model.ErrorCodeMoment{}
	if o.LastChange != nil {
		out = append(out, model.ErrorCodeMoment{Kind: model.CodeMomentChanged, At: o.LastChange.At})
	}
	if l := o.LiveSince; l != nil {
		switch l.Basis {
		case origin.LiveHistory:
			out = append(out, model.ErrorCodeMoment{Kind: model.CodeMomentLive, At: l.At, GapSeconds: o.GapSeconds})
		case origin.LiveBeforeHistory:
			out = append(out, model.ErrorCodeMoment{Kind: model.CodeMomentLive, At: l.HistoryFrom, Before: true})
		}
	}
	first := time.Time{}
	if f := o.FirstSeen; f != nil {
		first, _ = time.Parse(time.RFC3339, f.At)
		out = append(out, model.ErrorCodeMoment{Kind: model.CodeMomentFirstSeen, At: f.At, Before: f.Basis == firstSeenRetentionFloor})
	}
	if !episode.IsZero() && (first.IsZero() || episode.Sub(first) > sameMomentWithin) {
		out = append(out, model.ErrorCodeMoment{Kind: model.CodeMomentEpisode, At: database.Stamp(episode)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At }) // RFC 3339（UTC、到秒）按字面即按时间
	return out
}

// episodeReleases 这一回开始之前最近的发布里、还没列在「第一次出现之前」里的（老错误又出现时，要看的是这几次）
func (lc *locating) episodeReleases(ctx context.Context, hist []origin.Revision, episode time.Time, stackFiles []string) {
	if episode.IsZero() || len(hist) < 2 {
		return
	}
	for _, r := range lc.nearReleases(ctx, hist, episode, stackFiles) {
		listed := slices.ContainsFunc(lc.out.Origin.ReleasesBefore, func(b model.CodeReleaseNear) bool {
			return b.At == r.At && b.ToRevision == r.ToRevision
		})
		if !listed {
			lc.out.ReleasesBeforeEpisode = append(lc.out.ReleasesBeforeEpisode, r)
		}
	}
}
