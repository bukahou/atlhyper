package probes

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/probe"
)

// renewTolerance 到期时间往后推超过这么多才算续过期（到期时间由「记录时刻 + 剩余秒数」算出，有几秒的抖动）
const renewTolerance = time.Hour

// effectiveTarget 一个域名生效的配置：配置过的取库里的，否则默认值
func effectiveTarget(host string, stored map[string]*database.ProbeTarget) probe.Target {
	if t, ok := stored[host]; ok {
		return probe.Target{Host: host, Path: t.Path, Expect: t.Expect, IntervalSeconds: t.IntervalSeconds, FailAfter: t.FailAfter}
	}
	return probe.DefaultTarget(host)
}

// succeeded 按期望判一次结果算不算打得开（与 Agent 查「最近一次没打开」同一份判断）
func succeeded(statusCode int, errType, expect string) bool {
	return probe.Succeeded(statusCode, errType, expect)
}

// buildBars 最近 24 小时每半小时一格（不论有没有数据，格数固定）
func buildBars(buckets []probe.Bucket, r rule, now time.Time) []model.ProbeBar {
	step := time.Duration(model.ProbeBarSeconds) * time.Second
	byStart := make(map[int64]probe.Bucket, len(buckets))
	for _, b := range buckets {
		if at, err := time.Parse(time.RFC3339, b.At); err == nil {
			byStart[at.Unix()] = b
		}
	}
	first := now.UTC().Truncate(step).Add(-time.Duration(model.ProbeBarCount-1) * step)
	out := make([]model.ProbeBar, 0, model.ProbeBarCount)
	for i := 0; i < model.ProbeBarCount; i++ {
		from := first.Add(time.Duration(i) * step)
		b, ok := byStart[from.Unix()]
		out = append(out, model.ProbeBar{From: from.Format(time.RFC3339), State: barState(b, ok, r)})
	}
	return out
}

func barState(b probe.Bucket, ok bool, r rule) string {
	if !ok {
		return model.ProbeBarNone
	}
	failed, unverified := r.countsOf(b)
	return PointState(b.Count, failed, unverified)
}

// PointState 一格的状态（状态条与 AI 读的按格结果同一个判断）：没有探测 / 全部失败 / 有失败 / 有回应但不知道好不好 / 都打得开
func PointState(count, failed, unverified int64) string {
	switch {
	case count <= 0:
		return model.ProbeBarNone
	case failed >= count:
		return model.ProbeBarDown
	case failed > 0:
		return model.ProbeBarPartial
	case unverified > 0:
		return model.ProbeBarUnverified
	}
	return model.ProbeBarOK
}

// buildCert 证书：还剩几天、回看期内有没有续过、算不算快到期。
// 现在按 http 打的入口没有证书：回看期里记下过的是改打 http 之前 443 上那张（多半是入口控制器自己签的），不能拿来报到期
func buildCert(l *probe.HostLatest, now time.Time) *model.ProbeCert {
	if l == nil || l.CertNotAfter == "" || (len(l.Attempts) > 0 && schemeOf(l.Attempts[0]) == probe.SchemeHTTP) {
		return nil
	}
	notAfter, err := time.Parse(time.RFC3339, l.CertNotAfter)
	if err != nil {
		return nil
	}
	c := &model.ProbeCert{NotAfter: l.CertNotAfter, DaysLeft: int(notAfter.Sub(now).Hours() / 24)}
	if minAt, err := time.Parse(time.RFC3339, l.CertNotAfterMin); err == nil {
		c.Renewing = notAfter.Sub(minAt) > renewTolerance
	}
	c.Expiring = c.DaysLeft < model.ProbeCertWarnDays && !c.Renewing
	return c
}

// schemeOf 这一次用哪种方式打开的；改版前的 Agent 不带，那时只打 https
func schemeOf(a probe.Attempt) string {
	if a.Scheme == "" {
		return probe.SchemeHTTPS
	}
	return a.Scheme
}

// standing 一个域名现在的状态、连续失败几次；awaiting = 有结果但还下不了结论（刚改过检查地址，或以前打没打开成功过没读到）
func standing(r rule, latest *probe.HostLatest) (state string, failures int, awaiting bool) {
	if latest == nil || len(latest.Attempts) == 0 {
		return model.ProbeStateUnknown, 0, false
	}
	recent := r.current(latest)
	if len(recent) == 0 {
		return model.ProbeStateUnknown, 0, true
	}
	if r.outcomeOf(recent[0]) == outcomeInside {
		if r.reachUnread {
			return model.ProbeStateUnknown, 0, true
		}
		return model.ProbeStateInsideBlocked, 0, false
	}
	if r.outcomeOf(recent[0]) == outcomeUnverified {
		if r.configured || r.unread {
			return model.ProbeStateUnknown, 0, true
		}
		return model.ProbeStateUnverified, 0, false
	}
	failures = r.consecutiveFailures(recent)
	switch {
	case failures == 0:
		return model.ProbeStateOK, 0, false
	case failures >= r.target.FailAfter:
		return model.ProbeStateDown, failures, false
	}
	return model.ProbeStateFailing, failures, false
}

// buildItem 一个域名：现在的状态、状态条、最近一次、证书、标签
func buildItem(r rule, latest *probe.HostLatest, buckets []probe.Bucket, now time.Time) model.ProbeItem {
	t := r.target
	it := model.ProbeItem{
		Host: t.Host, Path: t.Path, Expect: t.Expect, FailAfter: t.FailAfter, Bars: buildBars(buckets, r, now), Cert: buildCert(latest, now),
	}
	var awaiting bool
	it.State, it.ConsecutiveFailures, awaiting = standing(r, latest)
	if recent := r.current(latest); len(recent) > 0 {
		last := recent[0]
		it.Last = &model.ProbeLast{At: last.At, Scheme: schemeOf(last), StatusCode: last.StatusCode, ErrorType: last.ErrorType, PhasesMs: latest.Phases, TotalMs: latest.TotalMs}
	}
	switch {
	case awaiting:
		it.Tag = model.ProbeTagAwaiting
	case it.State == model.ProbeStateUnknown:
		it.Tag = model.ProbeTagNoData
	case it.State == model.ProbeStateDown:
		it.Tag = model.ProbeTagUnreachable
	case it.State == model.ProbeStateFailing:
		it.Tag = model.ProbeTagFailing
	case it.State == model.ProbeStateInsideBlocked && r.outside != nil:
		it.Tag = model.ProbeTagConfirmedOutside
	case it.State == model.ProbeStateInsideBlocked:
		it.Tag = model.ProbeTagInsideBlocked
	case it.State == model.ProbeStateUnverified:
		it.Tag = model.ProbeTagUnverified
	case it.Cert != nil && it.Cert.Expiring:
		it.Tag = model.ProbeTagCertExpiring
	case it.Last.StatusCode >= 300:
		it.Tag = model.ProbeTagRedirected
	default:
		it.Tag = model.ProbeTagReachable
	}
	return it
}

// statusOf 通知模块用的一行
func statusOf(r rule, latest *probe.HostLatest, now time.Time) model.ProbeHostStatus {
	it := buildItem(r, latest, nil, now)
	st := model.ProbeHostStatus{
		Host: r.target.Host, Known: it.State != model.ProbeStateUnknown, Down: it.State == model.ProbeStateDown,
		ConsecutiveFailures: it.ConsecutiveFailures, FailAfter: r.target.FailAfter,
	}
	if it.Last != nil {
		st.LastErrorType, st.LastStatusCode = it.Last.ErrorType, it.Last.StatusCode
	}
	recent := r.current(latest)
	st.InsideBlocked = it.State == model.ProbeStateInsideBlocked && r.consecutive(recent, outcomeInside) >= r.target.FailAfter
	if st.InsideBlocked && r.outside != nil {
		st.OutsideConfirmed = &model.ProbeOutside{By: r.outside.ConfirmedBy, At: r.outside.ConfirmedAt.UTC().Format(time.RFC3339)}
	}
	st.LastFailureAt = lastFailureAt(recent, r)
	st.RecoveredAt = recoveredAt(recent, r)
	st.FailingSince = failingSince(recent, r)
	if it.Cert != nil {
		st.CertKnown, st.CertExpiring, st.CertDaysLeft, st.CertNotAfter = true, it.Cert.Expiring, it.Cert.DaysLeft, it.Cert.NotAfter
	}
	return st
}

// lastFailureAt 最近几次里最近一次没打开的时刻（新 → 旧找第一个）；没有失败过、没有结果或时刻读不出时为零
func lastFailureAt(recent []probe.Attempt, r rule) time.Time {
	for _, a := range recent {
		if r.outcomeOf(a) != outcomeFailed {
			continue
		}
		at, err := time.Parse(time.RFC3339, a.At)
		if err != nil {
			return time.Time{}
		}
		return at
	}
	return time.Time{}
}

// failingSince 现在这一段连续失败里最早那次的时刻：只有它前面还有一次不是失败的时才知道从哪开始；
// 最近一次不是失败、最近几次全都没打开（更早的滚出去了）、时刻读不出时为零
func failingSince(recent []probe.Attempt, r rule) time.Time {
	n := r.consecutiveFailures(recent)
	if n == 0 || n == len(recent) {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, recent[n-1].At)
	if err != nil {
		return time.Time{}
	}
	return at
}

// recoveredAt 最近几次里最近一次没打开之后第一次不再失败的那次（新 → 旧，取第一个没打开的前一个）；
// 最近一次就没打开、没有失败过、没有结果或时刻读不出时为零
func recoveredAt(recent []probe.Attempt, r rule) time.Time {
	for i, a := range recent {
		if r.outcomeOf(a) != outcomeFailed {
			continue
		}
		if i == 0 {
			return time.Time{}
		}
		at, err := time.Parse(time.RFC3339, recent[i-1].At)
		if err != nil {
			return time.Time{}
		}
		return at
	}
	return time.Time{}
}

// probeableHost 路由映射里的域名有通配的，不探测也不列
func probeableHost(host string) bool {
	return host != "" && !strings.Contains(host, "*")
}

// usualContentType 这个域名正常时的媒体类型：最近几次里（新 → 旧）第一次打得开、记下了回应头的那次；没有时为空串
func usualContentType(attempts []probe.Attempt, expect string) string {
	for _, a := range attempts {
		if a.HeadersKnown && succeeded(a.StatusCode, a.ErrorType, expect) {
			return a.ContentType
		}
	}
	return ""
}

// responderOf 一次探测是谁回的；没收到回应或没记下回应头为 nil
func responderOf(a probe.Attempt, usual string) *model.ProbeResponder {
	if !a.HeadersKnown || a.StatusCode == 0 {
		return nil
	}
	r := &model.ProbeResponder{Server: a.Server, ContentType: a.ContentType, UsualContentType: usual, ContentTypeMatch: model.ProbeContentTypeUnknown}
	switch {
	case usual == "":
	case a.ContentType == usual:
		r.ContentTypeMatch = model.ProbeContentTypeSame
	default:
		r.ContentTypeMatch = model.ProbeContentTypeDifferent
	}
	return r
}

// failureOf 一次没打开的探测：时刻、结果、是谁回的（usual 是这个域名正常时的媒体类型）
func failureOf(a probe.Attempt, usual string) *model.ProbeFailure {
	return &model.ProbeFailure{At: a.At, StatusCode: a.StatusCode, ErrorType: a.ErrorType, Responder: responderOf(a, usual)}
}
