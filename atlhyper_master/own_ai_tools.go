// own_ai_tools.go 「AI 应用」页要的 AtlHyper 自己那几样：报的身份、工具清单与调用记录。

package atlhyper_master

import (
	"AtlHyper/atlhyper_master/services/genai"
	"context"
	"slices"

	"AtlHyper/atlhyper_master/investigate/ai/ownrecords"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/mcpserver"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ownAITools 「AI 应用」页按工具那一栏要的 AtlHyper 自己那几样：链路里报的身份、现在的工具清单（哪几个开放给 MCP、
// 哪几个是交报告用的）、审计与时间线里的记录
func ownAITools(cfg *config.AppConfig, names []string, mcpEnabled bool, stats database.AIToolStatsRepository) genai.OwnTools {
	service, namespace, env := telemetry.SelfIdentity(context.Background(), cfg.Telemetry)
	var exposed []string
	if mcpEnabled {
		exposed = mcpserver.ExposedToolNames()
	}
	own := genai.OwnTools{Self: model.ServiceIdentity{Name: service, Namespace: namespace, Environment: env}, Records: ownrecords.NewOwnRecords(stats)}
	for _, name := range names {
		own.Tools = append(own.Tools, model.GenAIOwnTool{Name: name, MCP: slices.Contains(exposed, name)})
	}
	for _, name := range investigation.ReportToolNames() {
		own.Tools = append(own.Tools, model.GenAIOwnTool{Name: name, Report: true})
	}
	return own
}
