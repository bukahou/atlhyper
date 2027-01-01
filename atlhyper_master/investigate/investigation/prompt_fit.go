// 初步看法的提示词限在上限以内：超了先逐档截断（buildPromptWithTruncation，档位见 evidence_truncate.go）；
// 各档截断都用完仍超出上限时（方案、归并关系、节点资源这些不参与分档的节太长）：逐节按行缩短到上限以内，缩过的写明
package investigation

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/common/truncate"
)

// Token 预估常量
const (
	MaxPromptChars = 18000 // Prompt 最大字节数（~4500 tokens）；其中约 2000 是外来的文字那一段说明与各节的界线，不算材料
)

// buildPromptWithTruncation 构建 Prompt，超限时逐档截断（档位见 evidence_truncate.go truncLevels）；各档都用完仍超的，逐节按行缩短（fitSections），
// 返回的总在上限以内
func (src *sources) buildPromptWithTruncation(ev *incidentEvidence) *prompts.PromptPair {
	size := func(p *prompts.PromptPair) int { return len(p.System) + len(p.User) }
	prompt := prompts.BuildBackgroundPrompt(ev.promptContext(0))
	full := size(prompt)
	if full > MaxPromptChars*3/4 {
		log.Warn("Prompt 较长", "chars", full, "max", MaxPromptChars)
	}
	if full <= MaxPromptChars {
		return prompt
	}
	var pc *prompts.IncidentPromptContext
	for level := 1; level < len(truncLevels); level++ {
		pc = ev.promptContext(level)
		capLongSections(pc)
		prompt = prompts.BuildBackgroundPrompt(pc)
		if size(prompt) <= MaxPromptChars {
			log.Info("Prompt 截断成功", "chars", size(prompt), "full", full, "level", level)
			return prompt
		}
	}
	prompt = fitSections(pc, size)
	log.Warn("Prompt 逐节缩短后才在上限以内", "chars", size(prompt), "full", full, "max", MaxPromptChars)
	return prompt
}

// longSection 开始截断后，不参与分档的节各自最多多少字节：一节太长时先缩它自己，不拿时间线与实体去让
const longSection = 3000

// capLongSections 不参与分档的节超过 longSection 的按行缩短
func capLongSections(pc *prompts.IncidentPromptContext) {
	for _, section := range []*string{&pc.Previous, &pc.PeerPods, &pc.WorkloadConstraints, &pc.EntryPath, &pc.Platform, &pc.CodeLocations, &pc.NodeResources, &pc.SLOContext,
		&pc.JobStates, &pc.RecentErrorTraces, &pc.CoGroup, &pc.Links, &pc.DetectorTarget, &pc.ConditionTarget, &pc.Plans, &pc.PodStates} {
		*section = headLines(*section, longSection)
	}
}

// sectionFloors 每一轮各节最多留多少字节：一轮不够再来一轮更短的
var sectionFloors = []int{1200, 600, 240, 100}

// shrinkOrder 先缩离原因远的，最后缩概要（离原因近的一节越晚动）
func shrinkOrder(pc *prompts.IncidentPromptContext) []*string {
	return []*string{&pc.ConcurrentIncidents, &pc.HistoricalContext, &pc.Previous, &pc.PeerPods, &pc.WorkloadConstraints, &pc.EntryPath, &pc.CodeLocations,
		&pc.Platform,
		&pc.NodeResources, &pc.SLOContext, &pc.JobStates, &pc.RecentErrorTraces, &pc.CoGroup, &pc.Links, &pc.K8sEvents, &pc.DetectorTarget, &pc.ConditionTarget,
		&pc.Plans, &pc.PodStates, &pc.LastRunLogs, &pc.AffectedEntities, &pc.TimelineText, &pc.RootCauseEntity, &pc.IncidentSummary}
}

// fitSections 逐节缩短直到整条提示在上限以内。各节都是重要的（或最近的）写在前面，留开头；时间线从早到晚写，留最后几行
func fitSections(pc *prompts.IncidentPromptContext, size func(*prompts.PromptPair) int) *prompts.PromptPair {
	prompt := prompts.BuildBackgroundPrompt(pc)
	for _, floor := range sectionFloors {
		for _, section := range shrinkOrder(pc) {
			if size(prompt) <= MaxPromptChars {
				return prompt
			}
			if section == &pc.TimelineText || section == &pc.LastRunLogs { // 日志看末尾
				*section = tailLines(*section, floor)
			} else {
				*section = headLines(*section, floor)
			}
			prompt = prompts.BuildBackgroundPrompt(pc)
		}
	}
	return prompt
}

// headLines 按行留开头、不超过 limit 字节，写明后面还有几行没列；第一行就放不下时在字符边界截断。本来就不长的原样
func headLines(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	kept, used := 0, 0
	for kept < len(lines) && used+len(lines[kept])+1 <= limit {
		used += len(lines[kept]) + 1
		kept++
	}
	if kept == 0 {
		return truncate.Runes(lines[0], limit/3, "…") + "（材料太长，这一节后面的省略了）" // 一个汉字 3 字节
	}
	return strings.Join(lines[:kept], "\n") + fmt.Sprintf("\n（材料太长，这一节还有 %d 行没列）", len(lines)-kept)
}

// tailLines 按行留第一行（节名）与最后几行、不超过 limit 字节，写明前面有几行没列；最后一行就放不下时只留它的开头
func tailLines(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	head, rest := lines[0], lines[1:]
	from, used := len(rest), len(head)
	for from > 0 && used+len(rest[from-1])+1 <= limit {
		from--
		used += len(rest[from]) + 1
	}
	if from == len(rest) && len(rest) > 0 {
		from--
		rest[from] = truncate.Runes(rest[from], limit/3, "…")
	}
	return head + fmt.Sprintf("\n（材料太长，前面 %d 行没列）\n", from) + strings.Join(rest[from:], "\n")
}
