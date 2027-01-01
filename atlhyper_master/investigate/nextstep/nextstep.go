// Package nextstep 一起事件现在在哪一步、平台接下来按什么规则走：还要好多久才算恢复、恢复之后观察多久自动关闭、
// 再出问题算不算同一起。门槛一律取自推进事件的那几处（风险状态机、告警条件与自带检测、恢复观察期），⛔ 不在这里或提示词里另写数字。
// 给模型看的话：调查的上下文与事件详情工具共用
package nextstep

import (
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
)

// Describe 写成几句话；observation 只在恢复观察中有。已关闭的为空串（平台不会再对它做什么）
func Describe(inc *aiops.Incident, observation *aiops.IncidentObservation, loc *time.Location) string {
	if inc == nil || inc.ResolvedAt != nil || inc.State == aiops.StateStable {
		return ""
	}
	stamp := func(t time.Time) string { return modeltime.Stamp(t, loc) }
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }

	recovering := inc.State == aiops.StateRecovery
	switch {
	case recovering && observation != nil && observation.Since != nil && observation.CloseAt != nil:
		add("现在：已经恢复，在恢复观察中（从 %s 起）；到 %s 没有再出问题就自动关闭，不用人处理。", stamp(*observation.Since), stamp(*observation.CloseAt))
	case recovering:
		add("现在：已经恢复，在恢复观察中；从进入观察起 %s 没有再出问题就自动关闭，不用人处理。", span(observationOf(inc)))
	case inc.Clearing != nil:
		add("现在：已经回落（从 %s 起），正在确认；到 %s 没有回升就算恢复、进入恢复观察。", stamp(inc.Clearing.Since), stamp(inc.Clearing.ConfirmAt))
	default:
		add("现在：还在进行中，没有回落。")
	}
	if !recovering {
		add("怎样算恢复：%s", recoveryRule(inc))
		if period := observationOf(inc); period > 0 {
			add("恢复之后：观察 %s，期间没有再出问题就自动关闭，不用人处理。", span(period))
		} else {
			add("恢复之后：按计划内的中断算，确认恢复就关闭，不另外观察。")
		}
	}
	switch inc.RecurRule() {
	case aiops.RecurRuleReopen:
		within := span(time.Duration(model.IncidentRecurWithinSeconds) * time.Second)
		add("再出问题：恢复后不到 %s 又出问题算这一起的下一段，超过的另开一起。", within)
	case aiops.RecurRuleSame:
		add("再出问题：关闭之前都算这一起的下一段。")
	}
	if x := inc.Expected; inc.IsExpected() {
		add("它现在按计划内的中断算，到 %s 还没恢复就转成正常故障。", stamp(x.Until))
	}
	if len(inc.EvidenceGaps) > 0 {
		add("它依据的数据有几路断了：数据回来之前不判断回落与恢复，会一直停在这一步。")
	}
	return strings.Join(lines, "\n")
}

// recoveryRule 进行中的事件怎样才进入恢复观察（按是谁开的）
func recoveryRule(inc *aiops.Incident) string {
	probe, _ := alertcond.RecoveryHoldOf(alertcond.MetricProbeFailures, model.ConditionOpAbove)
	line, _ := alertcond.RecoveryHoldOf("", model.ConditionOpAbove)
	switch {
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == string(model.DetectorProbeUnreachable):
		return fmt.Sprintf("%s里每一次探测都打得开；中间失败一次就重新计时，时好时坏时会一直进行中。", span(probe))
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorMachineSilent:
		return "没有声音的机器都又送来了数据。"
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorScriptFailed:
		return "这个脚本再跑成功一次。"
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorScriptLate:
		return "这个脚本又跑了一次。"
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorContainerStopped:
		return "这个容器又跑起来了。"
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorDiskFilling:
		return "这块盘腾出了地方，照现在的速度也不会很快又满。"
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorMiddlewareTrouble:
		return fmt.Sprintf("说的那几样都没有了，并保持 %s。", span(model.MiddlewareBackAfter))
	case inc.Source == database.IncidentSourceDetector && inc.Detector != nil && inc.Detector.Key == aiops.DetectorHardwareFailing:
		return fmt.Sprintf("说的那几样都没有了：坏的盘换掉、少的盘补上；读不出的扇区 %d 天没有再变多，内存满一天没有再出错。", model.HealthGrowingDays)
	case inc.Source == database.IncidentSourceDetector:
		return fmt.Sprintf("检测的数回到线内并保持 %s。", span(line))
	case inc.Source == database.IncidentSourceCondition:
		return fmt.Sprintf("条件的数回到线内并保持 %s（盯「探测连续失败」的条件要 %s里每一次都打得开）。", span(line), span(probe))
	}
	below, hold := statemachine.ClearedRule(inc.State)
	return fmt.Sprintf("风险分（0–100）降到 %d 以下并保持 %s。服务的错误率、耗时、请求量按每一分钟的数看，从真的好了的那一刻起满这么久。请求很少的服务（与版本较旧的 Station 或 v3 的 Agent 报上来的）按最近 %s合计看：坏的那一段要移出这段时间分数才会降，「恢复」会比实际好了晚。",
		int(math.Round(below*100)), span(hold), span(apm.SnapshotWindow))
}

func observationOf(inc *aiops.Incident) time.Duration {
	return aiops.ObservationPeriodOf(inc.Source, inc.EscalatedAt != nil, inc.IsExpected())
}

// span 时长写成「N 小时」「N 分钟」
func span(d time.Duration) string {
	if d >= time.Hour && d%time.Hour == 0 {
		return fmt.Sprintf("%d 小时", int(d/time.Hour))
	}
	return fmt.Sprintf("%d 分钟", int(d.Round(time.Minute)/time.Minute))
}
