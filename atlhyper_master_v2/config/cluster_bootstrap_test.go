package config

import (
	"strings"
	"testing"
)

// testBootstrapToken 测试用占位令牌（⛔ 不是真实令牌；形状合规：固定开头 + 43 个字符）
const testBootstrapToken = "atlk_placeholder-not-real-0000000000000000000000000"

func TestLoad_ClusterBootstrap(t *testing.T) {
	tests := []struct {
		name           string
		clusterID      string
		token          string
		wantErr        []string // 错误里要有的；空 = 应当成功
		wantEnabled    bool
		wantTokenValue string
	}{
		{name: "都没给：不做首次登记"},
		{name: "两个都给", clusterID: "shop", token: testBootstrapToken, wantEnabled: true, wantTokenValue: testBootstrapToken},
		{name: "令牌带换行（从文件注入时常见）：去掉两侧空白", clusterID: "shop", token: testBootstrapToken + "\n", wantEnabled: true, wantTokenValue: testBootstrapToken},
		{name: "只给集群 ID", clusterID: "shop", wantErr: []string{"MASTER_BOOTSTRAP_CLUSTER_ID", "MASTER_BOOTSTRAP_AGENT_TOKEN"}},
		{name: "只给令牌", token: testBootstrapToken, wantErr: []string{"MASTER_BOOTSTRAP_CLUSTER_ID", "MASTER_BOOTSTRAP_AGENT_TOKEN"}},
		{name: "令牌只有空白等于没给", clusterID: "shop", token: "  \n", wantErr: []string{"MASTER_BOOTSTRAP_AGENT_TOKEN"}},
		{name: "令牌太短", clusterID: "shop", token: "atlk_short-token", wantErr: []string{"MASTER_BOOTSTRAP_AGENT_TOKEN"}},
		{name: "令牌没有固定开头", clusterID: "shop", token: strings.Repeat("placeholder", 6), wantErr: []string{"MASTER_BOOTSTRAP_AGENT_TOKEN", "atlk_"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			setRequired(t)
			t.Setenv("MASTER_BOOTSTRAP_CLUSTER_ID", tt.clusterID)
			t.Setenv("MASTER_BOOTSTRAP_AGENT_TOKEN", tt.token)

			cfg, err := Load()
			if len(tt.wantErr) == 0 {
				if err != nil {
					t.Fatalf("应当加载成功：%v", err)
				}
				if cfg.Bootstrap.Enabled() != tt.wantEnabled || cfg.Bootstrap.AgentToken != tt.wantTokenValue {
					t.Errorf("启用 = %v，want %v；令牌取值不对", cfg.Bootstrap.Enabled(), tt.wantEnabled)
				}
				return
			}
			if err == nil {
				t.Fatal("应当启动失败")
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("错误里应写明 %s：%v", want, err)
				}
			}
			if token := strings.TrimSpace(tt.token); token != "" && strings.Contains(err.Error(), token) {
				t.Error("错误里不能有令牌")
			}
		})
	}
}
