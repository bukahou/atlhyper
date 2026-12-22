package codelocate

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/codeframe"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codelocate/frames"
	"AtlHyper/atlhyper_master_v2/codelocate/origin"
	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// 帧映射的范围：只看最上面 framesConsidered 帧；目录树被截断时一次最多试读 maxProbeReads 次；
// 判是不是生成的代码一次最多读 maxGeneratedReads 个文件的文件头
const (
	framesConsidered  = 20
	maxProbeReads     = 5
	maxGeneratedReads = 8
)

// ErrorQuery 一种错误（与错误详情同一个时间段，命中同一份缓存）
type ErrorQuery struct {
	ClusterID, Fingerprint string
	From, To               time.Time
	// CanReadContent 有 traces.read：调用栈与样例是内容级
	CanReadContent bool
	// EpisodeReleases 另找这一回开始之前最近的发布（错误详情页要；调查另有变更的上下文，不为它多调 GitHub）
	EpisodeReleases bool
}

// locating 一次定位的中间结果
type locating struct {
	l     *Locator
	out   *model.ErrorCodeView
	sc    serviceCode
	sha   string // 线上那个提交（完整提交号）；读不了时为空
	idx   *frames.Index
	probe int // 已试读几次
	// generated 读过文件头的文件（仓库路径 → 是不是生成的）；没读到的不在里面
	generated map[string]bool
	headReads int // 已读几个文件的文件头
	// located 主位置与自己代码的帧（精确到行的，不含生成的代码），给新旧判断用
	located []locatedFrame
	// wantEpisodeReleases 见 ErrorQuery.EpisodeReleases
	wantEpisodeReleases bool
}

type locatedFrame struct {
	frameIndex int
	repoPath   string
	line       int
}

// LocateError 一种错误的代码位置与新旧判断：调用栈 → 日志记的源码位置 → 段上的 code.* → 按路由搜代码 → 定位不到（写原因码，⛔ 不编位置）。
// 每一步写明 method 与 precision；调 GitHub 的次数有上限，限流与失败按码说明（⛔ 不当成「没找到」）
func (l *Locator) LocateError(ctx context.Context, q ErrorQuery) (*model.ErrorCodeView, error) {
	if l.d.Errors == nil {
		return nil, ErrServiceNotFound
	}
	ev, err := l.d.Errors.CodeEvidence(ctx, errorgroups.DetailQuery{ClusterID: q.ClusterID, Fingerprint: q.Fingerprint, From: q.From, To: q.To, CanReadContent: q.CanReadContent})
	if err != nil {
		return nil, err
	}
	ctx = codehost.WithCallBudget(ctx, errorCodeCallBudget)
	out := &model.ErrorCodeView{Method: model.CodeMethodNone, Precision: model.CodePrecisionNone, Reasons: []string{}, Frames: []model.ErrorCodeFrame{},
		Candidates: []model.CodeCandidate{}, ReleasesBeforeEpisode: []model.CodeReleaseNear{}, Origin: model.CodeOrigin{Verdict: "unknown", Reasons: []string{}, Lines: []model.CodeLineRange{}, ReleasesBefore: []model.CodeReleaseNear{}}}
	if !q.CanReadContent {
		out.Reasons = append(out.Reasons, model.CodeLocContentHidden)
		out.Origin.Reasons = []string{model.CodeLocContentHidden}
		summarize(out, time.Time{}, l.now())
		return out, nil
	}
	in, err := l.inputs(ctx, q.ClusterID)
	if err != nil {
		return nil, err
	}
	sc := l.codeOf(ctx, in, ServiceID{ev.Namespace, ev.Service, ev.Environment})
	lc := &locating{l: l, out: out, sc: sc, wantEpisodeReleases: q.EpisodeReleases}
	sample := pickSample(ev)
	if sample != nil {
		out.SamplePod, out.SampleAt = sample.Pod, sample.Timestamp.UTC().Format(time.RFC3339)
	}
	lc.openTree(ctx, q.ClusterID, sample)

	switch {
	case len(ev.Samples) == 0:
		lc.reason(model.CodeLocNoSamples)
	case ev.Stack != nil:
		lc.byStack(ctx, ev.Stack)
	case ev.StackUnrecognized:
		lc.reason(model.CodeLocStackUnrecognized)
	default:
		lc.reason(model.CodeLocNoStack)
	}
	if out.Primary == nil && len(ev.Samples) > 0 {
		lc.fallbacks(ctx, ev)
	}
	lc.origin(ctx, q.ClusterID, ev)
	summarize(out, ev.EpisodeStart, l.now())
	return out, nil
}

// pickSample 用哪条样例：带认得出的调用栈的那条，没有时第一条
func pickSample(ev *errorgroups.CodeEvidence) *apm.ErrorSample {
	switch {
	case ev.StackSample >= 0 && ev.StackSample < len(ev.Samples):
		return &ev.Samples[ev.StackSample]
	case len(ev.Samples) > 0:
		return &ev.Samples[0]
	}
	return nil
}

func (lc *locating) reason(code string) {
	for _, r := range lc.out.Reasons {
		if r == code {
			return
		}
	}
	lc.out.Reasons = append(lc.out.Reasons, code)
}

// openTree 认出仓库与样例跑的提交、取目录树；读不了时写原因（之后每一步都只按已有的说）
func (lc *locating) openTree(ctx context.Context, clusterID string, sample *apm.ErrorSample) {
	sc := lc.sc
	lc.out.Source = model.CodeSourceRef{Repo: sc.repo, RepoBasis: sc.c.view.RepoBasis, Private: sc.private}
	if sc.reason != "" {
		lc.reason(sc.reason)
		return
	}
	rev, basis, how := lc.l.sampleRevision(ctx, clusterID, sc, sample)
	if rev == "" {
		lc.reason(model.CodeLocRevisionUnknown)
		return
	}
	lc.out.Source.SampleRevision = how
	if how == model.CodeSampleRevUnknown {
		lc.reason(model.CodeLocSampleRevisionUnknown) // 按现在线上的提交定位：行号可能不是出错时的
	}
	full, err := lc.l.resolve(ctx, sc.repo, rev)
	if err != nil {
		if errors.Is(err, codehost.ErrNotFound) {
			lc.reason(model.CodeLocRevisionUnknown) // 版本号末尾只是形状像提交号，仓库里没有
		} else {
			lc.reason(reasonOf(err))
		}
		return
	}
	lc.sha = full
	lc.out.Source.Revision, lc.out.Source.Short, lc.out.Source.RevisionBasis = full, shortSHA(full), basis
	tree, err := lc.l.d.Code.Tree(ctx, sc.repo, full)
	if err != nil {
		lc.reason(reasonOf(err))
		lc.sha = ""
		return
	}
	lc.idx = frames.NewIndex(tree.Paths, tree.Truncated)
	lc.out.TreeTruncated = tree.Truncated
}

// mapFrame 一帧对到仓库；目录树被截断、树里没有时逐个试读（总共最多 maxProbeReads 次）
func (lc *locating) mapFrame(ctx context.Context, f frames.Frame) frames.Mapping {
	m := frames.Map(lc.idx, f, lc.sc.subdir)
	for _, p := range m.Probes {
		if lc.probe >= maxProbeReads {
			break
		}
		lc.probe++
		if _, err := lc.l.d.Code.ReadFile(ctx, lc.sc.repo, p, lc.sha); err == nil || errors.Is(err, codehost.ErrTooLarge) { // 太大 = 有这个文件
			return frames.Mapping{RepoPath: p, Match: frames.MatchExact}
		} else if !errors.Is(err, codehost.ErrNotFound) {
			lc.reason(reasonOf(err))
			break
		}
	}
	if len(m.Probes) > 0 {
		lc.reason(model.CodeLocTreeTruncated)
	}
	return m
}

// isGenerated 这个文件是不是生成的（文件头的公认标记）；一个文件只读一次，与片段同一份缓存。
// 没读到（限流、太大、次数用完……）时按不是生成的算，并写原因：没判
func (lc *locating) isGenerated(ctx context.Context, repoPath string) bool {
	if !frames.HasGeneratedMarker(repoPath) {
		return false
	}
	if g, done := lc.generated[repoPath]; done {
		return g
	}
	if lc.headReads >= maxGeneratedReads {
		lc.reason(model.CodeLocGeneratedUnchecked)
		return false
	}
	lc.headReads++
	f, err := lc.l.d.Code.ReadFile(ctx, lc.sc.repo, repoPath, lc.sha)
	if err != nil {
		lc.reason(model.CodeLocGeneratedUnchecked)
		return false
	}
	if lc.generated == nil {
		lc.generated = map[string]bool{}
	}
	lc.generated[repoPath] = frames.IsGenerated(repoPath, f.Content)
	return lc.generated[repoPath]
}

// markGenerated 从出错那一帧往外认生成的代码（不算自己的代码），记下自己写的、精确到行的帧；
// 自己写的够新旧判断看的帧数就停，后面的帧进不了主位置也进不了新旧判断，不为它们读文件
func (lc *locating) markGenerated(ctx context.Context) (anyGenerated bool) {
	for i := range lc.out.Frames {
		f := &lc.out.Frames[i]
		if f.Match != frames.MatchExact {
			continue
		}
		if len(lc.located) < origin.StackFrames && lc.isGenerated(ctx, f.RepoPath) {
			f.Class, anyGenerated = model.ErrorFrameGenerated, true
			continue
		}
		if f.Line > 0 {
			lc.located = append(lc.located, locatedFrame{frameIndex: f.Index, repoPath: f.RepoPath, line: f.Line})
		}
	}
	return anyGenerated
}

// byStack 第 1 步：调用栈的帧对到仓库；归属按「在这个服务的仓库里找得到」，没有代码来源时退回 codeframe 的名单；
// 在仓库里但文件是生成的另算一种，不当成出错的地方
func (lc *locating) byStack(ctx context.Context, st *model.ErrorStack) {
	out := lc.out
	firstAmbiguous := -1
	for i, sf := range st.Frames {
		f := model.ErrorCodeFrame{Index: i, Function: sf.Function, File: sf.File, Line: sf.Line, Class: sf.Class, Match: model.CodeMatchSkipped, Candidates: []string{}}
		if lc.idx != nil && i < framesConsidered {
			m := lc.mapFrame(ctx, frames.Frame{Function: sf.Function, File: sf.File, Line: sf.Line})
			f.Match, f.RepoPath = m.Match, m.RepoPath
			if m.Candidates != nil {
				f.Candidates = m.Candidates
			}
			f.Class = string(codeframe.Lib)
			if m.Match != frames.MatchNotFound {
				f.Class = string(codeframe.Own)
			}
			if m.Match == frames.MatchExact {
				f.URL = BlobURL(lc.sc.repo, lc.sha, m.RepoPath, sf.Line, 0)
			}
		}
		out.Frames = append(out.Frames, f)
		if f.Class == string(codeframe.Own) && f.Match == frames.MatchAmbiguous && firstAmbiguous < 0 {
			firstAmbiguous = len(out.Frames) - 1
		}
	}
	if lc.idx == nil {
		return // 读不了仓库：帧照旧（名单判归属），原因已写
	}
	anyGenerated := lc.markGenerated(ctx)
	for _, f := range out.Frames {
		if f.Match == frames.MatchExact && f.Class != model.ErrorFrameGenerated {
			out.Method, out.Precision = model.CodeMethodStack, model.CodePrecisionLine
			if f.Line <= 0 {
				out.Precision = model.CodePrecisionFunction
			}
			out.Primary = &model.ErrorCodePrimary{FrameIndex: f.Index, RepoPath: f.RepoPath, Line: f.Line, Function: f.Function, URL: f.URL}
			return
		}
	}
	if firstAmbiguous >= 0 {
		amb := out.Frames[firstAmbiguous]
		out.Method, out.Precision = model.CodeMethodStack, model.CodePrecisionCandidates
		for _, p := range amb.Candidates {
			out.Candidates = append(out.Candidates, model.CodeCandidate{RepoPath: p, Line: amb.Line, Via: model.CodeMethodStack, URL: BlobURL(lc.sc.repo, lc.sha, p, amb.Line, 0)})
		}
		return
	}
	if anyGenerated {
		lc.reason(model.CodeLocOnlyGenerated)
		return
	}
	lc.reason(model.CodeLocNoOwnFrame)
}
