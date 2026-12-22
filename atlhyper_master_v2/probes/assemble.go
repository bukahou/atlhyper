package probes

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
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

// consecutiveFailures 从最近一次往回数，连续几次没打开
func consecutiveFailures(attempts []probe.Attempt, expect string) int {
	n := 0
	for _, a := range attempts {
		if succeeded(a.StatusCode, a.ErrorType, expect) {
			break
		}
		n++
	}
	return n
}

// buildBars 最近 24 小时每半小时一格（不论有没有数据，格数固定）
func buildBars(buckets []probe.Bucket, expect string, now time.Time) []model.ProbeBar {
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
		out = append(out, model.ProbeBar{From: from.Format(time.RFC3339), State: barState(b, ok, expect)})
	}
	return out
}

func barState(b probe.Bucket, ok bool, expect string) string {
	if !ok {
		return model.ProbeBarNone
	}
	good := b.Class2
	if expect == probe.Expect2xx3xx {
		good += b.Class3
	}
	return PointState(b.Count, max(0, b.Count-good))
}

// PointState 一格的状态（状态条与 AI 读的按格结果同一个判断）：没有探测 / 都打得开 / 有失败 / 全部失败
func PointState(count, failed int64) string {
	switch {
	case count <= 0:
		return model.ProbeBarNone
	case failed <= 0:
		return model.ProbeBarOK
	case failed >= count:
		return model.ProbeBarDown
	}
	return model.ProbeBarPartial
}

// buildCert 证书：还剩几天、回看期内有没有续过、算不算快到期
func buildCert(l *probe.HostLatest, now time.Time) *model.ProbeCert {
	if l == nil || l.CertNotAfter == "" {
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

// buildItem 一个域名：现在的状态、状态条、最近一次、证书、标签
func buildItem(t probe.Target, latest *probe.HostLatest, buckets []probe.Bucket, now time.Time) model.ProbeItem {
	it := model.ProbeItem{
		Host: t.Host, Path: t.Path, Expect: t.Expect, FailAfter: t.FailAfter,
		State: model.ProbeStateUnknown, Bars: buildBars(buckets, t.Expect, now), Tag: model.ProbeTagNoData,
	}
	it.Cert = buildCert(latest, now)
	if latest != nil && len(latest.Attempts) > 0 {
		last := latest.Attempts[0]
		it.Last = &model.ProbeLast{At: last.At, StatusCode: last.StatusCode, ErrorType: last.ErrorType, PhasesMs: latest.Phases, TotalMs: latest.TotalMs}
		it.ConsecutiveFailures = consecutiveFailures(latest.Attempts, t.Expect)
		switch {
		case it.ConsecutiveFailures == 0:
			it.State = model.ProbeStateOK
		case it.ConsecutiveFailures >= t.FailAfter:
			it.State = model.ProbeStateDown
		default:
			it.State = model.ProbeStateFailing
		}
	}
	switch {
	case it.State == model.ProbeStateDown:
		it.Tag = model.ProbeTagUnreachable
	case it.State == model.ProbeStateFailing:
		it.Tag = model.ProbeTagFailing
	case it.Cert != nil && it.Cert.Expiring:
		it.Tag = model.ProbeTagCertExpiring
	case it.State == model.ProbeStateOK && it.Last.ErrorType == "" && it.Last.StatusCode >= 300:
		it.Tag = model.ProbeTagRedirected
	case it.State != model.ProbeStateUnknown:
		it.Tag = model.ProbeTagReachable
	}
	return it
}

// statusOf 通知模块用的一行
func statusOf(t probe.Target, latest *probe.HostLatest, now time.Time) model.ProbeHostStatus {
	it := buildItem(t, latest, nil, now)
	st := model.ProbeHostStatus{
		Host: t.Host, Known: it.State != model.ProbeStateUnknown, Down: it.State == model.ProbeStateDown,
		ConsecutiveFailures: it.ConsecutiveFailures, FailAfter: t.FailAfter,
	}
	if it.Last != nil {
		st.LastErrorType, st.LastStatusCode = it.Last.ErrorType, it.Last.StatusCode
	}
	st.LastFailureAt = lastFailureAt(latest, t.Expect)
	st.RecoveredAt = recoveredAt(latest, t.Expect)
	st.FailingSince = failingSince(latest, t.Expect)
	if it.Cert != nil {
		st.CertKnown, st.CertExpiring, st.CertDaysLeft, st.CertNotAfter = true, it.Cert.Expiring, it.Cert.DaysLeft, it.Cert.NotAfter
	}
	return st
}

// lastFailureAt 最近几次里最近一次没打开的时刻（新 → 旧找第一个）；都打得开、没有结果或时刻读不出时为零
func lastFailureAt(latest *probe.HostLatest, expect string) time.Time {
	if latest == nil {
		return time.Time{}
	}
	for _, a := range latest.Attempts {
		if succeeded(a.StatusCode, a.ErrorType, expect) {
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

// failingSince 现在这一段连续失败里最早那次的时刻：只有它前面还有一次打得开时才知道从哪开始；
// 最近一次打得开、最近几次全都没打开（更早的滚出去了）、时刻读不出时为零
func failingSince(latest *probe.HostLatest, expect string) time.Time {
	if latest == nil {
		return time.Time{}
	}
	n := consecutiveFailures(latest.Attempts, expect)
	if n == 0 || n == len(latest.Attempts) {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, latest.Attempts[n-1].At)
	if err != nil {
		return time.Time{}
	}
	return at
}

// recoveredAt 最近几次里最近一次没打开之后第一次打得开的那次（新 → 旧，取第一个没打开的前一个）；
// 最近一次就没打开、都打得开、没有结果或时刻读不出时为零
func recoveredAt(latest *probe.HostLatest, expect string) time.Time {
	if latest == nil {
		return time.Time{}
	}
	for i, a := range latest.Attempts {
		if succeeded(a.StatusCode, a.ErrorType, expect) {
			continue
		}
		if i == 0 {
			return time.Time{}
		}
		at, err := time.Parse(time.RFC3339, latest.Attempts[i-1].At)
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
