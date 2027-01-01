package wiring

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/apitoken"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/mcpserver"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
)

// NewProgramAccess 成员连着的外部程序，核对它的表结构版本够。没打开 MCP 入口时也要：以前开着时连上的，改密码、停用时照样要断开
func NewProgramAccess(ctx context.Context, cfg *config.AppConfig, db *database.DB, transport programaccess.DocumentTransport) (*programaccess.ProgramAccess, error) {
	programs, err := programaccess.NewProgramAccess(programAccessConfig(cfg, db, transport))
	if err != nil {
		return nil, err
	}
	if err := programs.CheckSchema(ctx); err != nil {
		return nil, err
	}
	if programs.Enabled() {
		log.Info("MCP 入口已打开", "endpoint", programs.Endpoint(), "trustedPrograms", programs.TrustedPrograms())
	}
	return programs, nil
}

func programAccessConfig(cfg *config.AppConfig, db *database.DB, transport programaccess.DocumentTransport) programaccess.Config {
	return programaccess.Config{
		DB: db.Conn, Dialect: db.Engine.KernelDialects().ProgramAccess, Users: db.User, Waiting: db.MCPRequests, RootKey: cfg.Encryption.Key,
		Enabled: cfg.MCP.Enabled, PublicURL: cfg.Server.PublicURL, TrustedPrograms: cfg.MCP.TrustedPrograms, Transport: transport,
		Reconfirm: reconfirmSchedule(cfg),
	}
}

// NewMCPServer MCP 入口：外部 AI 客户端凭服务账号的访问令牌，或成员本人允许之后签给它的访问令牌，调用开放名单里的只读工具
func NewMCPServer(cfg *config.AppConfig, svc service.Service, db *database.DB, programs *programaccess.ProgramAccess, tools *toolkit.Registry, base toolbase.Base) (*mcpserver.Server, error) {
	entry, err := mcpserver.NewServer(mcpserver.Config{
		Tools:         tools,
		Base:          base,
		Authenticator: apitoken.NewAuthenticator(svc, svc, time.Now),
		Programs:      programs,
		Clusters:      svc,
		Audit:         db.Audit,
		Allowed: func(level int, permission string) bool {
			return middleware.Allowed(level, middleware.Permission(permission))
		},
		// 每个等级一份工具清单：服务账号最高到 Operator，成员可以是任何一级
		Levels:             middleware.RoleLevels(),
		ClientIPHeader:     cfg.Server.ClientIPHeader,
		RateLimitPerMinute: cfg.MCP.RateLimitPerMinute,
		MaxResultRunes:     cfg.MCP.MaxResultChars,
		// 比工具自己的执行超时多留一些，让工具先报出自己的超时
		CallTimeout: cfg.AI.ToolTimeout + 15*time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("初始化 MCP 入口: %w", err)
	}
	return entry, nil
}
