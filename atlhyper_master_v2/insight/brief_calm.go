package insight

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
)

// calmSource 平时那一块另外要的数据
type calmSource interface {
	// GetSignalFreshness 各信号多久没有新数据：认出集群失联、监控断了
	GetSignalFreshness(ctx context.Context, clusterID string) (*model.FreshnessResponse, error)
	// GetSLODomains 各入口的目标与现在（与 SLO 页同一份）：有没达标的时才取，说得出是哪几个
	GetSLODomains(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	// ListServiceRows 服务清单：几个正常、几个还说不准，发布之后变差了的是哪几个
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, scope apm.ServiceScope) (*model.ServiceListView, error)
	// MemoryNearLimit 内存一直贴着上限的各容器，最要紧的在前（与容量页同一份）
	MemoryNearLimit(clusterID string) []aiops.MemoryNearLimit
}

// calmInput 已经读到的几样；为 nil 的没读到
type calmInput struct {
	ov   *model.IncidentsOverview
	risk *aiops.ClusterRisk
	sig  *model.OverviewSignals
	slo  *model.SLOSummary
	// services 服务清单（与服务页同一份）
	services *model.ServiceListView
}

// calm 没有进行中的事件（或读不到有没有）时：先定是哪一种说法，再给三个数与值得看一眼的
func (b *Briefer) calm(ctx context.Context, clusterID string, out *model.OverviewBrief, in calmInput, now time.Time, failed func(string, error)) {
	fresh, err := b.src.GetSignalFreshness(ctx, clusterID)
	if err != nil {
		failed(model.BriefPartFreshness, err)
		fresh = nil
	}
	if in.services, err = b.src.ListServiceRows(ctx, clusterID, nil, apm.ServiceScope{}); err != nil {
		failed(model.BriefPartServices, err)
		in.services = nil
	}
	calmState(out, in, fresh, now)
	out.Suggestions = plainPhrases(phrases.CodeAskLast24h, phrases.CodeAskSlowestService, phrases.CodeAskTightestNode)
	out.Calm = &model.BriefCalm{KPIs: calmKPIs(in.sig), Watch: b.watch(ctx, clusterID, in, now)}
	if in.ov != nil {
		out.Calm.Last7d = &in.ov.Last7d
	}
	out.Calm.Watch.Outdated = out.Pill != model.BriefPillAllClear && out.Pill != model.BriefPillLearning
}

// calmState 五种说法：没有出事 / 还在学平时 / 读不到 / 集群失联 / 监控断了。后三种不说没有出事
func calmState(out *model.OverviewBrief, in calmInput, fresh *model.FreshnessResponse, now time.Time) {
	say := func(pill string, tone model.Tone, title model.Phrase, body ...model.Phrase) {
		out.Pill, out.Tone, out.Title, out.Body = pill, tone, title, body
	}
	telemetry := model.SignalFreshnessItem{}
	if fresh != nil {
		if i := slices.IndexFunc(fresh.Signals, func(s model.SignalFreshnessItem) bool { return s.Signal == "metrics" }); i >= 0 {
			telemetry = fresh.Signals[i]
		}
	}
	learning := learning(in.ov, now)
	switch {
	case fresh != nil && fresh.Headline.Status == model.FreshnessStale && fresh.Headline.At != nil:
		at := map[string]any{"at": *fresh.Headline.At}
		say(model.BriefPillLost, model.ToneWarn, model.NewPhrase(phrases.CodeBriefLost, at), model.NewPhrase(phrases.CodeBriefLostThen, at))
	case in.ov == nil:
		say(model.BriefPillUnknown, model.ToneWarn, model.NewPhrase(phrases.CodeBriefIncidentsUnknown, nil), model.NewPhrase(phrases.CodeBriefUnknownThen, nil))
	case fresh == nil || in.sig.Nodes == 0 && in.sig.Basis == nil:
		say(model.BriefPillUnknown, model.ToneWarn, model.NewPhrase(phrases.CodeBriefDataUnknown, nil), model.NewPhrase(phrases.CodeBriefUnknownThen, nil))
	case telemetry.Status == model.FreshnessStale && telemetry.LastDataAt != "":
		say(model.BriefPillBlind, model.ToneWarn, model.NewPhrase(phrases.CodeBriefBlind, map[string]any{"at": telemetry.LastDataAt}), model.NewPhrase(phrases.CodeBriefBlindThen, nil))
	case telemetry.Status == model.FreshnessStale, telemetry.Status == model.FreshnessAbsent && !learning:
		say(model.BriefPillBlind, model.ToneWarn, model.NewPhrase(phrases.CodeBriefBlindNever, nil), model.NewPhrase(phrases.CodeBriefBlindThen, nil))
	case learning:
		say(model.BriefPillLearning, model.ToneOK, model.NewPhrase(phrases.CodeBriefCalmLearning, map[string]any{"at": *in.ov.WatchedSince}), scopePhrases(in, telemetry, true)...)
	default:
		say(model.BriefPillAllClear, model.ToneOK, model.NewPhrase(phrases.CodeBriefCalm, nil), scopePhrases(in, telemetry, false)...)
	}
}

// scopePhrases 看着几个服务、网址、节点，和平时一不一样；发布之后变差的点名，还说不准的写几个。还在学、读不到风险时不说一不一样
func scopePhrases(in calmInput, telemetry model.SignalFreshnessItem, learning bool) []model.Phrase {
	if telemetry.Status == model.FreshnessNotInstalled {
		return []model.Phrase{model.NewPhrase(phrases.CodeBriefScopeK8s, map[string]any{"nodes": in.sig.Nodes})}
	}
	hosts := 0
	if in.slo != nil {
		hosts = in.slo.Total
	}
	params := map[string]any{"services": in.sig.Services, "hosts": hosts, "nodes": in.sig.Nodes}
	but := releaseBrief(in.services)
	if in.services != nil {
		params["services"] = len(in.services.Items)
		if n := in.services.Facets.Health.Unknown; n > 0 && !learning {
			but = append(but, model.NewPhrase(phrases.CodeBriefUnsure, map[string]any{"count": n}))
		}
	}
	odd := 0
	if in.risk != nil {
		notes, more := anomalyNotes(in.risk)
		odd = len(notes) + more
	}
	code := phrases.CodeBriefScope
	switch {
	case learning || in.risk == nil || in.slo == nil || in.services == nil:
		code = phrases.CodeBriefScopeWatched
	case odd > 0:
		params["count"] = odd
		code = phrases.CodeBriefScopeExcept
	case len(but) > 0: // 先说是哪几个，再说「其余的都和平时一样」：不让人往下找
		return append(but, model.NewPhrase(phrases.CodeBriefScopeBut, params))
	}
	return append([]model.Phrase{model.NewPhrase(code, params)}, but...)
}
