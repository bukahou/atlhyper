package insight

import (
	"cmp"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// releaseWords 同一件事在两处的说法：服务详情（一句完整的话）、总览「值得看一眼」（小字）
type releaseWords struct{ slower, slowerUsual, errors, gone string }

var (
	serviceReleaseWords = releaseWords{phrases.CodeServiceReleaseSlower, phrases.CodeServiceReleaseSlowerUsual, phrases.CodeServiceReleaseErrors, phrases.CodeServiceReleaseGone}
	watchReleaseWords   = releaseWords{phrases.CodeWatchReleaseSlower, phrases.CodeWatchReleaseSlowerUsual, phrases.CodeWatchReleaseErrors, phrases.CodeWatchReleaseGone}
)

// releasePhrases 发布之后变差了、还没好的说法（请求没了、错误在前，变慢在后）；没有变差、已经好了的为空
func releasePhrases(o *model.ReleaseOutcome, words releaseWords) (out []model.Phrase) {
	if o == nil || o.State != model.ReleaseStillWorse {
		return nil
	}
	for _, m := range o.Worse {
		usual := 0.0
		if m.Usual != nil {
			usual = *m.Usual
		}
		switch {
		case m.Kind == model.ReleaseWorseGone && m.Before != nil:
			out = append(out, model.NewPhrase(words.gone, map[string]any{"at": o.At, "minutes": m.Minutes, "beforePerMin": *m.Before, "afterPerMin": m.After}))
		case m.Kind == model.ReleaseWorseErrors:
			out = append(out, model.NewPhrase(words.errors, map[string]any{"at": o.At, "afterPct": m.After, "usualPct": usual}))
		case m.Before == nil:
			out = append(out, model.NewPhrase(words.slowerUsual, map[string]any{"at": o.At, "afterMs": m.After, "usualMs": usual}))
		default:
			metric := map[string]string{"p95Ms": "P95", "p99Ms": "P99"}[m.Metric]
			out = append(out, model.NewPhrase(words.slower, map[string]any{"at": o.At, "minutes": m.Minutes, "metric": metric, "beforeMs": *m.Before, "afterMs": m.After}))
		}
	}
	return out
}

// worseReleases 清单里发布之后变差了、还没好的几行，照清单的先后（按影响）
func worseReleases(v *model.ServiceListView) (out []model.ServiceRow) {
	if v == nil {
		return nil
	}
	for _, r := range v.Items {
		if r.Release != nil {
			out = append(out, r)
		}
	}
	return out
}

// releaseBrief 总览最上面点名的那一句：一个时写它是请求没了、错误变多了还是变慢了，几个时先点一个、写几个；没有时为空
func releaseBrief(v *model.ServiceListView) (out []model.Phrase) {
	rows := worseReleases(v)
	switch {
	case len(rows) == 0:
		return nil
	case len(rows) > 1:
		return []model.Phrase{model.NewPhrase(phrases.CodeBriefReleaseWorse, map[string]any{"name": rows[0].Name, "count": len(rows)})}
	}
	code := phrases.CodeBriefReleaseSlower
	if w := rows[0].Release.Worse; len(w) > 0 {
		code = cmp.Or(map[string]string{model.ReleaseWorseErrors: phrases.CodeBriefReleaseErrors, model.ReleaseWorseGone: phrases.CodeBriefReleaseGone}[w[0].Kind], code)
	}
	return []model.Phrase{model.NewPhrase(code, map[string]any{"name": rows[0].Name})}
}

// releaseNote 发布不影响现在这句结论时补的一句：刚发布还在看、变差过已经好了或看不出好没好、发布前就在变差的、没查到；都不是时没有。
// normal = 眼下说的是正常：「之前就在变差、之后没有更差」只在不正常时补（说明不是那次发布带来的），正常时补上就自相矛盾了
func releaseNote(o *model.ReleaseOutcome, normal bool) (model.Phrase, bool) {
	if o == nil {
		return model.Phrase{}, false
	}
	switch o.State {
	case model.ReleaseWatching:
		return model.NewPhrase(phrases.CodeServiceReleaseWatching, map[string]any{"at": o.At, "minutes": o.Minutes}), true
	case model.ReleaseRecovered:
		return model.NewPhrase(phrases.CodeServiceReleaseRecovered, map[string]any{"at": o.At}), true
	case model.ReleaseUnclear:
		return model.NewPhrase(phrases.CodeServiceReleaseUnclear, map[string]any{"at": o.At}), true
	case model.ReleaseAlreadyWorse:
		return model.NewPhrase(phrases.CodeServiceReleaseAlready, map[string]any{"at": o.At}), !normal
	case model.ReleaseAlreadyRecovered:
		return model.NewPhrase(phrases.CodeServiceReleaseFixed, map[string]any{"at": o.At}), true
	case model.ReleaseUnread:
		return model.NewPhrase(phrases.CodeServiceReleaseUnread, nil), true
	}
	return model.Phrase{}, false
}
