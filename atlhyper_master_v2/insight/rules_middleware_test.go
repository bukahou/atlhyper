package insight

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

func middlewareOf(tone model.Tone, code, name string) model.MiddlewareSystem {
	return model.MiddlewareSystem{ID: "redis/shop/" + name, Kind: "redis", Namespace: "shop", Name: name, Status: model.ViewStatus{Tone: tone, Code: code}}
}

func TestOfMiddleware(t *testing.T) {
	down := middlewareOf(model.ToneCrit, model.MiddlewareStatusLinkDown, "cache")
	lag := middlewareOf(model.ToneWarn, model.MiddlewareStatusLagging, "queue")
	fine := middlewareOf(model.ToneOK, "ok", "session")
	locked := middlewareOf(model.ToneUnknown, "needs_password", "vault")
	traced := middlewareOf(model.ToneUnknown, model.MiddlewareStatusOnlyInTraces, "")
	traced.TracesOnly = &model.MiddlewareTracesOnly{Why: "outside"}
	for name, c := range map[string]struct {
		state    model.MiddlewareListState
		troubled int
		systems  []model.MiddlewareSystem
		tone     model.Tone
		headline string
		detail   []string
	}{
		"没有报过":     {model.MiddlewareNotReported, 0, nil, model.ToneUnknown, CodeMiddlewareNotReported, nil},
		"一套都没有":    {model.MiddlewareNone, 0, nil, model.ToneUnknown, CodeMiddlewareNone, nil},
		"关着":       {model.MiddlewareOff, 0, []model.MiddlewareSystem{locked, traced}, model.ToneUnknown, CodeMiddlewareOff, []string{CodeMiddlewareNoneRead, CodeMiddlewareMoreTraces}},
		"都好":       {model.MiddlewareListed, 0, []model.MiddlewareSystem{fine, locked}, model.ToneOK, CodeMiddlewareFine, []string{CodeMiddlewareUnread}},
		"两套有事":     {model.MiddlewareListed, 2, []model.MiddlewareSystem{down, lag, fine}, model.ToneCrit, CodeMiddlewareTrouble, []string{CodeMiddlewareMore}},
		"都没有数":     {model.MiddlewareListed, 0, []model.MiddlewareSystem{locked, traced}, model.ToneUnknown, CodeMiddlewareNoneRead, []string{CodeMiddlewareMoreTraces}},
		"只从链路里看得到": {model.MiddlewareListed, 0, []model.MiddlewareSystem{traced}, model.ToneUnknown, CodeMiddlewareOnlyTraces, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := OfMiddleware(&model.MiddlewareList{State: c.state, Troubled: c.troubled, Systems: c.systems})
			if got.Tone != c.tone || got.Headline.Code != c.headline || len(got.Detail) != len(c.detail) {
				t.Fatalf("%+v", got)
			}
			for i, code := range c.detail {
				if got.Detail[i].Code != code || got.Detail[i].Params["count"] != 1 {
					t.Errorf("第 %d 句 %+v，要 %s", i, got.Detail[i], code)
				}
			}
			if named := len(got.Actions) == 1 && got.Actions[0].Target.Ref == "redis/shop/cache"; named != (c.troubled > 0) {
				t.Errorf("点得到最要紧的那一套：%+v", got.Actions)
			}
			if c.troubled > 0 && (got.Headline.Params["system"] != "Redis shop/cache" || got.Headline.Params["middlewareStatus"] != model.MiddlewareStatusLinkDown) {
				t.Errorf("说的不是最要紧的那一套：%+v", got.Headline.Params)
			}
		})
	}
}
