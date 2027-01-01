package probes

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/probe"
)

// 一次没打开的是谁回的：网关自己回的 404（媒体类型与正常时不同、带网关的 Server 头）⇒ different；
// 应用自己回的 503（与正常时同为 application/json）⇒ same；最近几次没有打得开的 ⇒ unknown；
// 改版前的 Agent 探测的（没记下回应头）与没收到回应的 ⇒ 不给 responder
func TestFailureOf_Responder(t *testing.T) {
	def := probe.DefaultTarget("shop.example.com")
	ok := probe.Attempt{At: "2026-12-01T12:09:00Z", StatusCode: 200, HeadersKnown: true, ContentType: "application/json"}
	gateway404 := probe.Attempt{At: "2026-12-01T12:09:30Z", StatusCode: 404, HeadersKnown: true, Server: "gw-a", ContentType: "text/plain"}
	app503 := probe.Attempt{At: "2026-12-01T12:09:30Z", StatusCode: 503, HeadersKnown: true, ContentType: "application/json"}
	legacy404 := probe.Attempt{At: "2026-12-01T12:09:30Z", StatusCode: 404}
	refused := probe.Attempt{At: "2026-12-01T12:09:30Z", ErrorType: probe.ErrorConnect}

	// failed 这次没打开的；recent 最近几次（新 → 旧），从里面取正常时的媒体类型
	item := func(failed probe.Attempt, recent ...probe.Attempt) struct{ LastFailure *model.ProbeFailure } {
		return struct{ LastFailure *model.ProbeFailure }{failureOf(failed, usualContentType(recent, def.Expect))}
	}
	got := item(gateway404, ok).LastFailure
	if got == nil || got.StatusCode != 404 || got.At != gateway404.At || got.Responder == nil ||
		*got.Responder != (model.ProbeResponder{Server: "gw-a", ContentType: "text/plain", ContentTypeMatch: model.ProbeContentTypeDifferent, UsualContentType: "application/json"}) {
		t.Fatalf("网关回的 404：%+v %+v", got, got.Responder)
	}
	if r := item(app503, ok).LastFailure.Responder; r == nil || r.ContentTypeMatch != model.ProbeContentTypeSame || r.Server != "" {
		t.Errorf("应用回的 503：%+v", r)
	}
	if r := item(gateway404, gateway404).LastFailure.Responder; r == nil || r.ContentTypeMatch != model.ProbeContentTypeUnknown || r.UsualContentType != "" {
		t.Errorf("没有打得开的可比：%+v", r)
	}
	if f := item(legacy404, ok).LastFailure; f == nil || f.StatusCode != 404 || f.Responder != nil {
		t.Errorf("改版前的 Agent 探测的：%+v", f)
	}
	if f := item(refused, ok).LastFailure; f == nil || f.ErrorType != probe.ErrorConnect || f.Responder != nil {
		t.Errorf("没收到回应：%+v", f)
	}
	// 改版前的 Agent 的正常回应不算「正常时的媒体类型」
	legacyOK := probe.Attempt{At: "2026-12-01T12:09:00Z", StatusCode: 200}
	if r := item(gateway404, legacyOK).LastFailure.Responder; r == nil || r.ContentTypeMatch != model.ProbeContentTypeUnknown {
		t.Errorf("正常那次没记下回应头时不比：%+v", r)
	}
}
