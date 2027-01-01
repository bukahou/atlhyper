// atlhyper_master_v2/model/notify_validation.go
// 通知设置的输入校验（纯函数）。
//
// ⛔ 错误文案会原样返回给调用方：只说哪一项不对，不回显用户填的 Webhook 地址或密码
package model

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/aiops/severity"
)

// NotifySource 告警来源
type NotifySource string

const (
	NotifySourceIncident  NotifySource = "incident"  // AIOps 事件
	NotifySourceHeartbeat NotifySource = "heartbeat" // Agent 心跳
	NotifySourceTelemetry NotifySource = "telemetry" // 监控数据断了（采集器停了、库查不了）
	NotifySourceProbe     NotifySource = "probe"     // 外部探测：从外面打不开、证书快到期（改为开事件后不再产生；旧告警、送达记录与已建的路由 / 静默规则里还有）
)

// ErrInvalidNotifyInput 通知设置的输入不合规；接口据此返回 400
var ErrInvalidNotifyInput = errors.New("通知设置不合规")

const (
	maxNotifyNameRunes      = 64
	maxNotifyCommentRunes   = 256
	maxNotifyMatcherLength  = 253 // 集群 ID、命名空间、主体键的长度上限
	maxNotifyWebhookLength  = 2048
	maxNotifySecretLength   = 512
	maxNotifyRecipients     = 50
	maxNotifyRuleClusters   = 100
	maxNotifySilencePeriod  = 30 * 24 * time.Hour
	minNotifyFlapThreshold  = 0
	maxNotifyFlapThreshold  = 20
	minNotifyGroupWait      = 0
	maxNotifyGroupWait      = 600
	minNotifyGroupInterval  = 30
	maxNotifyGroupInterval  = 86400
	minNotifyRepeatInterval = 300
	maxNotifyRepeatInterval = 604800
	// 反复合并的三个时长（秒）：0 = 不合并 / 不压恢复 / 每次都发
	minNotifyReoccur = 0
	maxNotifyReoccur = 86400
)

func invalidNotify(field, problem string, params map[string]any, format string, args ...any) error {
	return NewInputProblem(ErrInvalidNotifyInput, field, problem, params, format, args...)
}

// ValidateNotifyPolicy 校验策略：十二个字段都必须给出，取值在范围内。
// 默认接收人是否都存在由 service 对照库里的数据检查
func ValidateNotifyPolicy(req *UpdateNotifyPolicyRequest) error {
	switch {
	case req.IncidentAlertsEnabled == nil:
		return invalidNotify("incidentAlertsEnabled", ProblemRequired, nil, "缺少 incidentAlertsEnabled")
	case req.MinSeverity == nil:
		return invalidNotify("minSeverity", ProblemRequired, nil, "缺少 minSeverity")
	case req.NotifyResolved == nil:
		return invalidNotify("notifyResolved", ProblemRequired, nil, "缺少 notifyResolved")
	case req.WarningFlapThreshold == nil:
		return invalidNotify("warningFlapThreshold", ProblemRequired, nil, "缺少 warningFlapThreshold")
	case req.GroupWaitSeconds == nil:
		return invalidNotify("groupWaitSeconds", ProblemRequired, nil, "缺少 groupWaitSeconds")
	case req.GroupIntervalSeconds == nil:
		return invalidNotify("groupIntervalSeconds", ProblemRequired, nil, "缺少 groupIntervalSeconds")
	case req.RepeatIntervalSeconds == nil:
		return invalidNotify("repeatIntervalSeconds", ProblemRequired, nil, "缺少 repeatIntervalSeconds")
	case req.DefaultReceiverIDs == nil:
		return invalidNotify("defaultReceiverIds", ProblemRequired, nil, "缺少 defaultReceiverIds")
	case req.ReoccurWindowSeconds == nil:
		return invalidNotify("reoccurWindowSeconds", ProblemRequired, nil, "缺少 reoccurWindowSeconds")
	case req.ReoccurSettleSeconds == nil:
		return invalidNotify("reoccurSettleSeconds", ProblemRequired, nil, "缺少 reoccurSettleSeconds")
	case req.ReoccurNoticeIntervalSeconds == nil:
		return invalidNotify("reoccurNoticeIntervalSeconds", ProblemRequired, nil, "缺少 reoccurNoticeIntervalSeconds")
	}
	for field, value := range map[string]int{"reoccurWindowSeconds": *req.ReoccurWindowSeconds, "reoccurSettleSeconds": *req.ReoccurSettleSeconds,
		"reoccurNoticeIntervalSeconds": *req.ReoccurNoticeIntervalSeconds} {
		if err := validateNotifyRange(field, value, minNotifyReoccur, maxNotifyReoccur); err != nil {
			return err
		}
	}
	if err := validateNotifySeverity("minSeverity", *req.MinSeverity); err != nil {
		return err
	}
	if err := validateNotifyRange("warningFlapThreshold", *req.WarningFlapThreshold, minNotifyFlapThreshold, maxNotifyFlapThreshold); err != nil {
		return err
	}
	if err := validateNotifyTiming(req.GroupWaitSeconds, req.GroupIntervalSeconds, req.RepeatIntervalSeconds); err != nil {
		return err
	}
	return validateNotifyReceiverIDs("defaultReceiverIds", *req.DefaultReceiverIDs)
}

// validateNotifyTiming 三个时间参数的取值范围（策略与规则相同）；nil 表示没给，不校验
func validateNotifyTiming(groupWait, groupInterval, repeatInterval *int) error {
	if groupWait != nil {
		if err := validateNotifyRange("groupWaitSeconds", *groupWait, minNotifyGroupWait, maxNotifyGroupWait); err != nil {
			return err
		}
	}
	if groupInterval != nil {
		if err := validateNotifyRange("groupIntervalSeconds", *groupInterval, minNotifyGroupInterval, maxNotifyGroupInterval); err != nil {
			return err
		}
	}
	if repeatInterval != nil {
		if err := validateNotifyRange("repeatIntervalSeconds", *repeatInterval, minNotifyRepeatInterval, maxNotifyRepeatInterval); err != nil {
			return err
		}
	}
	return nil
}

func validateNotifyRange(field string, value, min, max int) error {
	if value < min || value > max {
		return invalidNotify(field, ProblemOutOfRange, map[string]any{"min": min, "max": max}, "%s 须在 %d–%d 之间", field, min, max)
	}
	return nil
}

func validateNotifySeverity(field, value string) error {
	if severity.Rank(value) == 0 {
		return invalidNotify(field, ProblemNotAllowed, nil, "%s 须为 low / medium / high / critical 之一", field)
	}
	return nil
}

func validateNotifySource(field, value string) error {
	switch NotifySource(value) {
	case NotifySourceIncident, NotifySourceHeartbeat, NotifySourceTelemetry, NotifySourceProbe:
		return nil
	}
	return invalidNotify(field, ProblemNotAllowed, nil, "%s 须为 incident / heartbeat / telemetry / probe 之一", field)
}

// validateNotifyReceiverIDs id 须为正数且不重复
func validateNotifyReceiverIDs(field string, ids []int64) error {
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return invalidNotify(field, ProblemReceiverMissing, nil, "%s 里的接收人 id 须为正数", field)
		}
		if seen[id] {
			return invalidNotify(field, ProblemDuplicate, nil, "%s 里的接收人不能重复", field)
		}
		seen[id] = true
	}
	return nil
}

// validateNotifyName 名称必填、有字数上限、不含控制字符
func validateNotifyName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return invalidNotify("name", ProblemRequired, nil, "名称不能为空")
	case utf8.RuneCountInString(name) > maxNotifyNameRunes:
		return invalidNotify("name", ProblemTooLong, map[string]any{"max": maxNotifyNameRunes}, "名称不能超过 %d 个字", maxNotifyNameRunes)
	case containsControlRune(name):
		return invalidNotify("name", ProblemControlChar, nil, "名称不能包含控制字符")
	}
	return nil
}

// ValidateNotifyRule 校验路由规则。接收人是否都存在由 service 对照库里的数据检查。
// receiverIds 可以为空：命中这条规则的告警不发给任何人
func ValidateNotifyRule(req *NotifyRuleRequest) error {
	if err := validateNotifyName(req.Name); err != nil {
		return err
	}
	if req.MinSeverity != "" {
		if err := validateNotifySeverity("minSeverity", req.MinSeverity); err != nil {
			return err
		}
	}
	if len(req.ClusterIDs) > maxNotifyRuleClusters {
		return invalidNotify("clusterIds", ProblemTooMany, map[string]any{"max": maxNotifyRuleClusters}, "clusterIds 不能超过 %d 个", maxNotifyRuleClusters)
	}
	for _, clusterID := range req.ClusterIDs {
		if clusterID == "" {
			return invalidNotify("clusterIds", ProblemRequired, nil, "clusterIds 里不能有空串")
		}
		if err := validateNotifyMatcher("clusterIds", clusterID); err != nil {
			return err
		}
	}
	for _, source := range req.Sources {
		if err := validateNotifySource("sources", source); err != nil {
			return err
		}
	}
	if err := validateNotifyReceiverIDs("receiverIds", req.ReceiverIDs); err != nil {
		return err
	}
	return validateNotifyTiming(req.GroupWaitSeconds, req.GroupIntervalSeconds, req.RepeatIntervalSeconds)
}

// validateNotifyMatcher 匹配条件（集群 ID、命名空间、主体键）
func validateNotifyMatcher(field, value string) error {
	return CheckScopeField(ErrInvalidNotifyInput, field, value)
}

// CheckScopeField 范围里的一项（集群 ID、命名空间、主体键；静默、路由规则、维护时段共用）：有长度上限、不含控制字符。
// 不合规时是 kind 那一类的 InputProblem
func CheckScopeField(kind error, field, value string) error {
	switch {
	case len(value) > maxNotifyMatcherLength:
		return NewInputProblem(kind, field, ProblemTooLong, map[string]any{"max": maxNotifyMatcherLength}, "%s 过长", field)
	case containsControlRune(value):
		return NewInputProblem(kind, field, ProblemControlChar, nil, "%s 不能包含控制字符", field)
	}
	return nil
}

// ValidateNotifyRuleMatch 校验试匹配的输入
func ValidateNotifyRuleMatch(req *NotifyRuleMatchRequest) error {
	if err := validateNotifyMatcher("clusterId", req.ClusterID); err != nil {
		return err
	}
	if err := validateNotifySource("source", req.Source); err != nil {
		return err
	}
	return validateNotifySeverity("severity", req.Severity)
}

// ParseNotifySilence 校验新建静默的输入并解析出起止时间。
//
// 开始时间留空 = 现在；结束须晚于开始、晚于现在；时长不超过 30 天；说明必填、不超过 256 字
func ParseNotifySilence(req *CreateNotifySilenceRequest, now time.Time) (startsAt, endsAt time.Time, err error) {
	fail := func(field, problem string, params map[string]any, format string, args ...any) (time.Time, time.Time, error) {
		return time.Time{}, time.Time{}, invalidNotify(field, problem, params, format, args...)
	}
	for field, value := range map[string]string{"clusterId": req.ClusterID, "namespace": req.Namespace, "subject": req.Subject} {
		if err := validateNotifyMatcher(field, value); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	comment := strings.TrimSpace(req.Comment)
	switch {
	case comment == "":
		return fail("comment", ProblemRequired, nil, "说明不能为空")
	case utf8.RuneCountInString(comment) > maxNotifyCommentRunes:
		return fail("comment", ProblemTooLong, map[string]any{"max": maxNotifyCommentRunes}, "说明不能超过 %d 个字", maxNotifyCommentRunes)
	case containsControlRune(comment):
		return fail("comment", ProblemControlChar, nil, "说明不能包含控制字符")
	}

	startsAt = now
	if req.StartsAt != "" {
		if startsAt, err = time.Parse(time.RFC3339, req.StartsAt); err != nil {
			return fail("startsAt", ProblemFormat, nil, "startsAt 须为 RFC 3339 时间")
		}
	}
	if endsAt, err = time.Parse(time.RFC3339, req.EndsAt); err != nil {
		return fail("endsAt", ProblemFormat, nil, "endsAt 须为 RFC 3339 时间")
	}
	switch {
	case !endsAt.After(startsAt):
		return fail("endsAt", ProblemNotAfterStart, nil, "结束时间须晚于开始时间")
	case !endsAt.After(now):
		return fail("endsAt", ProblemInThePast, nil, "结束时间须晚于现在")
	case endsAt.Sub(startsAt) > maxNotifySilencePeriod:
		return fail("endsAt", ProblemTooFar, map[string]any{"days": int(maxNotifySilencePeriod / (24 * time.Hour))}, "静默时长不能超过 30 天")
	}
	return startsAt.UTC(), endsAt.UTC(), nil
}
