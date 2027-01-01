package codelocate

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/origin"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 第一次出现的依据
const (
	firstSeenErrorGroup     = "error_group"
	firstSeenRetentionFloor = "retention_floor"
)

// origin 新旧判断：取改这几行的提交、它随哪次发布上线、这种错误第一次出现，交给 origin.Decide（规则只在那一处）
func (lc *locating) origin(ctx context.Context, clusterID string, ev *errorgroups.CodeEvidence) {
	o := &lc.out.Origin
	in := origin.Input{Precise: lc.out.Precision == model.CodePrecisionLine && len(lc.located) > 0,
		NotLocated: lc.out.Primary == nil && len(lc.out.Candidates) == 0, LocateReasons: lc.out.Reasons,
		RevisionUnknown: lc.out.Source.SampleRevision == model.CodeSampleRevUnknown}
	if !ev.FirstSeen.IsZero() {
		in.FirstSeen = ev.FirstSeen
		in.FirstSeenFloor = ev.FirstSeen.Before(lc.l.now().AddDate(0, 0, -model.ErrorRetentionDays))
		o.FirstSeen = &model.CodeFirstSeen{At: database.Stamp(ev.FirstSeen), Basis: firstSeenErrorGroup}
		if in.FirstSeenFloor {
			o.FirstSeen.Basis = firstSeenRetentionFloor
		}
	}
	hist := []origin.Revision(nil)
	if lc.sha != "" {
		hist = lc.l.history(ctx, clusterID, lc.sc)
	}
	// 三样互不相干，一起问代码托管：改动随哪次发布上线、第一次出现之前的发布、这一回之前的发布
	stackFiles := lc.stackFiles()
	var beforeFirst, beforeEpisode []model.CodeReleaseNear
	var wg sync.WaitGroup
	if in.Precise {
		wg.Go(func() {
			lc.lastChange(ctx, &in)
			if in.Change != nil {
				lc.liveSince(ctx, &in, hist)
			}
		})
	}
	if len(hist) > 1 && !in.FirstSeen.IsZero() {
		wg.Go(func() { beforeFirst = lc.nearReleases(ctx, hist, ev.FirstSeen, stackFiles) })
	}
	if lc.wantEpisodeReleases && len(hist) > 1 && !ev.EpisodeStart.IsZero() {
		wg.Go(func() { beforeEpisode = lc.nearReleases(ctx, hist, ev.EpisodeStart, stackFiles) })
	}
	wg.Wait()
	v := origin.Decide(in)
	o.Verdict, o.Reasons = v.Verdict, v.Reasons
	if v.Verdict == origin.VerdictIntroduced && in.Live != nil {
		gap := int64(in.FirstSeen.Sub(in.Live.At) / time.Second)
		o.GapSeconds = &gap
	}
	o.ReleasesBefore = append(o.ReleasesBefore, beforeFirst...)
	lc.episodeReleases(beforeEpisode)
}

// stackFiles 栈上自己的代码（精确到行的）是哪几个文件
func (lc *locating) stackFiles() []string {
	var out []string
	for _, f := range lc.located {
		if !slices.Contains(out, f.repoPath) {
			out = append(out, f.repoPath)
		}
	}
	return out
}

// nearReleases before 之前最近的几次发布带进来的改动
func (lc *locating) nearReleases(ctx context.Context, hist []origin.Revision, before time.Time, stackFiles []string) []model.CodeReleaseNear {
	workload := lc.sc.workloadKey()
	var out []model.CodeReleaseNear
	for _, r := range origin.NearReleases(ctx, lc.l.d.Code, lc.sc.repo, hist, before, stackFiles) {
		out = append(out, model.CodeReleaseNear{At: database.Stamp(r.At), Workload: workload, FromRevision: codehost.ShortSHA(r.FromRevision),
			ToRevision: codehost.ShortSHA(r.ToRevision), Compared: r.Compared, Commits: r.Commits, TouchedStackFiles: r.TouchedStackFiles})
	}
	return out
}

// lastChange 前 3 帧、各前后 3 行的按行追溯（同一个文件只追溯一次）；有一个文件追溯失败就说不清（⛔ 不拿一部分当全部）
func (lc *locating) lastChange(ctx context.Context, in *origin.Input) {
	locs := make([]origin.Located, 0, len(lc.located))
	for _, f := range lc.located {
		locs = append(locs, origin.Located{FrameIndex: f.frameIndex, RepoPath: f.repoPath, Line: f.line})
	}
	ws := origin.Windows(locs)
	o := &lc.out.Origin
	type traced struct {
		ranges []codehost.BlameRange
		err    error
	}
	byPath := map[string]*traced{}
	var wg sync.WaitGroup
	for _, w := range ws {
		if byPath[w.Path] != nil {
			continue
		}
		t := &traced{}
		byPath[w.Path] = t
		wg.Go(func() { t.ranges, t.err = lc.l.d.Code.Blame(ctx, lc.sc.repo, lc.sha, w.Path) })
	}
	wg.Wait()
	blames := map[string][]codehost.BlameRange{}
	for _, w := range ws {
		o.Lines = append(o.Lines, model.CodeLineRange{FrameIndex: w.FrameIndex, Path: w.Path, From: w.From, To: w.To})
		if err := byPath[w.Path].err; err != nil {
			in.ChangeReason = originReasonOf(err)
			return
		}
		blames[w.Path] = byPath[w.Path].ranges
	}
	c, ok := origin.LatestChange(ws, blames)
	if !ok {
		in.ChangeReason = origin.ReasonBlameFailed
		return
	}
	in.Change = &c
	o.LastChange = &model.CodeCommitRef{SHA: c.Commit.SHA, Short: codehost.ShortSHA(c.Commit.SHA), Title: c.Commit.Title(), Author: c.Commit.Author,
		At: database.Stamp(c.Commit.Date), URL: commitURL(lc.sc.repo, c.Commit.SHA), FrameIndex: c.Window.FrameIndex}
}

// liveSince 改动随哪次发布上线（版本历史里最早一个包含它的）
func (lc *locating) liveSince(ctx context.Context, in *origin.Input, hist []origin.Revision) {
	live, err := origin.FirstContaining(ctx, lc.l.d.Code, lc.sc.repo, in.Change.Commit.SHA, hist)
	switch {
	case errors.Is(err, origin.ErrNoHistory):
		in.LiveReason = origin.ReasonNoHistory
		return
	case err != nil:
		in.LiveReason = originReasonOf(err)
		return
	}
	in.Live = &live
	ls := &model.CodeLiveSince{Basis: live.Basis, Revision: codehost.ShortSHA(live.Revision), HistoryFrom: database.Stamp(live.HistoryFrom)}
	if !live.At.IsZero() {
		ls.At = database.Stamp(live.At)
	}
	lc.out.Origin.LiveSince = ls
}

// originReasonOf 调 GitHub 失败 → 新旧判断的原因码（与定位同一套码）
func originReasonOf(err error) string {
	switch reasonOf(err) {
	case model.CodeLocGitHubRateLimited, model.CodeLocSearchRateLimited:
		return origin.ReasonGitHubRateLimited
	case model.CodeLocCallBudgetExceeded:
		return origin.ReasonCallBudgetExhausted
	}
	if errors.Is(err, codehost.ErrNotFound) {
		return origin.ReasonBlameFailed
	}
	return origin.ReasonGitHubFailed
}
