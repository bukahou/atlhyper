// ai_tools_wiring.go 装配主控：读代码仓的客户端与 AI 工具。

package atlhyper_master

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/code/codechanges"
	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codehost/githubhost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
)

// newGitHubReads 读 GitHub 的客户端，与经它读仓库的那一层；没配或没连上时各自为 nil，用到代码的功能不可用
func newGitHubReads(cfg *config.AppConfig, db *database.DB) (github.Client, codehost.CodeHost) {
	// 初始化 GitHub Client（可选，未配置则跳过）
	var ghClient github.Client
	if cfg.GitHub.AppID > 0 && cfg.GitHub.PrivateKeyPath != "" {
		var err error
		ghClient, err = github.NewClient(github.Config{
			AppID:          cfg.GitHub.AppID,
			AppSlug:        cfg.GitHub.AppSlug,
			PrivateKeyPath: cfg.GitHub.PrivateKeyPath,
		})
		if err != nil {
			log.Warn("GitHub Client 初始化失败，GitHub 集成不可用", "err", err)
		} else {
			// 从数据库恢复 Installation ID
			inst, _ := db.GitHubInstall.Get(context.Background())
			if inst != nil {
				if setter, ok := ghClient.(interface{ SetInstallationID(int64) }); ok {
					setter.SetInstallationID(inst.InstallationID)
				}
				log.Info("GitHub Client 初始化完成", "installationID", inst.InstallationID)
			} else {
				log.Info("GitHub Client 初始化完成（未连接）")
			}
		}
	}
	// 读仓库（目录树、文件、追溯、提交、比较、搜索）：GitHub 实现 + 按内容寻址的缓存与每次请求的调用上限
	var codeHost codehost.CodeHost
	if ghClient != nil {
		host, err := githubhost.NewGitHubCodeHost(ghClient.InstallationHTTPClient(), githubhost.Options{})
		if err != nil {
			log.Warn("读仓库的客户端初始化失败，代码相关功能不可用", "err", err)
		} else {
			codeHost = codehost.NewCachedCodeHost(host)
		}
	}

	return ghClient, codeHost
}

// aiToolParts AI 工具的底座，与工具、页面共用的几样（环境体检、定位到代码、代码改动）
type aiToolParts struct {
	environment *envcheck.Service
	codeSources *codelocate.Locator
	codeChanges *codechanges.Service
	base        toolbase.Base
}

// newAITools 工具先登记进 AI 服务的注册表，再造底座，底座接回给对话与调查
func newAITools(cfg *config.AppConfig, modules moduleParts, services serviceParts, codeHost codehost.CodeHost) (aiToolParts, error) {
	// 注册 AI 工具（定义都在 investigate/ai/tools；可选依赖缺失的工具不注册，清单里也就没有它）
	environmentCheck := wiring.NewEnvironmentCheck(modules.db, modules.store, services.query, modules.probes, modules.machines) // 页面与 AI 的 query_environment 同一份
	toolDeps := aitools.Deps{
		EntryPaths:  modules.entryPaths,
		Clusters:    services.facade,
		Overview:    services.facade,
		Commands:    modules.hourStats, // 按时间窗查服务统计时与服务页同一份数；其余原样下发
		ToolTimeout: cfg.AI.ToolTimeout,
		AIOps:       modules.engine,
		SummarizeIncident: func(ctx context.Context, incidentID string) (any, error) {
			return modules.enricher.Summarize(ctx, incidentID)
		},
		Snapshots: modules.store,
		Events:    modules.db.Event,
		Changes:   services.facade,
		Chains:    services.facade,
		Pods:      modules.podMetrics,
		SLORoutes: services.facade,
		// describe ConfigMap：与页面 ConfigMap 详情同一个查询
		ConfigMaps: services.facade,
		// 页面已有结论的同一个出处
		SLOView: services.facade, History: services.facade,
		Errors:   modules.errorGroups,
		Capacity: modules.capacity,
		Nodes:    services.facade, Machines: services.facade, Middleware: services.facade, Platform: modules.platformHealth, Environment: environmentCheck,
		Services: services.facade, ServiceHours: modules.hourStats,
		Incidents:         services.facade,
		IncidentsOverview: services.facade,
		Releases:          releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: services.facade, Changes: services.facade, APM: modules.queries}),
		Plans:             modules.planner,
		Probes:            modules.probes,
	}
	// 代码改动（错误详情、变更时间线）：读哪些仓库与 AI 的代码工具同一份范围（公开的 + 名单里的私有仓库）
	// 代码来源（设置 · 代码来源、服务详情、AI 的 code_source、代码改动同一份）：仓库能不能读与 AI 的代码工具同一份范围
	codeLocateDeps := codelocate.Deps{Snapshots: modules.store, Registrations: modules.db.CodeRegistrations, Images: modules.imageMeta, History: modules.db.CodeLocate, Errors: modules.errorGroups}
	var ghScope *aitools.GitHubRepoScope
	if codeHost != nil {
		// GitHub 工具只读公开仓库 + 显式列入白名单的私有仓库
		ghScope = aitools.NewGitHubRepoScope(codeHost, cfg.AI.GitHubPrivateRepos)
		codeLocateDeps.Readability, codeLocateDeps.Visibility, codeLocateDeps.Code = ghScope, ghScope, codeHost
	}
	codeSources := codelocate.NewCodeLocator(codeLocateDeps)
	toolDeps.CodeSources, toolDeps.CodeLocator = codeSources, codeSources
	// 调查与复盘的上下文多「代码位置」一节（挂在事件上的错误由后端先对到代码）；交报告时按同一份代码托管核对代码位置
	modules.enricher.SetCodeLocations(codeSources, modules.errorGroups, codeHost)
	services.query.ConformanceQuery.SetCodeSources(codeSources) // 接入体检的「代码来源」一项
	codeChanges := codechanges.NewCodeChangeService(codechanges.Deps{Sources: codeSources, Changes: services.facade, Snapshots: modules.store})
	if codeHost != nil {
		codeChanges = codechanges.NewCodeChangeService(codechanges.Deps{GitHub: codeHost, Scope: ghScope, Sources: codeSources, Changes: services.facade, Snapshots: modules.store})
		toolDeps.GitHub = codeHost
		toolDeps.GitHubScope = ghScope
	}
	aitools.Register(modules.aiService.Tools(), toolDeps)
	// AI 工具底座：对话、深度分析、复盘起草、MCP 调工具的唯一门（权限、敏感上限、审计、下发者、留存都在那一处）
	toolBase, err := toolbase.NewToolBase(modules.aiService.Tools(), modules.db.Audit, toolbase.Options{ContentRetention: cfg.Database.AIToolResultRetention, TestTools: cfg.TestTools.List()})
	if err != nil {
		return aiToolParts{}, fmt.Errorf("初始化 AI 工具底座: %w", err)
	}
	modules.aiService.SetToolBase(toolBase)
	modules.enricher.SetTools(toolBase) // 初步看法的材料：退出过的容器最后的日志
	// 回答旁「引用的数据」与「你还可以」：快照里的现值与曲线、事件状态、有没有等批准的方案
	modules.aiService.SetRefResolver(aitools.NewRefResolver(modules.store, modules.engine, modules.planner, modules.podMetrics))
	modules.aiService.SetErrorGroupNames(modules.errorGroups) // 步骤里按指纹查错误时写这种错误的名字
	log.Info("AI 工具注册完成", "tools", modules.aiService.Tools().Names())

	return aiToolParts{environment: environmentCheck, codeSources: codeSources, codeChanges: codeChanges, base: toolBase}, nil
}
