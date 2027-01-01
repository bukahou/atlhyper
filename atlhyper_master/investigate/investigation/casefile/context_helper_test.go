package casefile

import (
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/store/database"
)

// contextOf 只有这几样证据时的完整上下文
func contextOf(inc *database.AIOpsIncident, entities []*database.AIOpsIncidentEntity, timeline []*database.AIOpsIncidentTimeline, historical []*database.AIOpsIncident) *prompts.IncidentPromptContext {
	return (&IncidentEvidence{Incident: inc, Entities: entities, Timeline: timeline, Historical: historical}).PromptContext(0)
}
