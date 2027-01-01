package atlhyper_master

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/self/config"
)

// 第一个模型服务商的名字写错：打开任何资源之前就启动失败，说清是哪一项
func TestReadStartup_UnknownAISeed(t *testing.T) {
	cfg := &config.AppConfig{AgentSDK: config.AgentSDKConfig{AuthMode: "enforce", MaxSnapshotMB: 1}}
	if _, err := readStartup(cfg); err != nil {
		t.Fatalf("没给时照常：%v", err)
	}
	cfg.AI.Seed.Provider = "antropic"
	if _, err := readStartup(cfg); err == nil || !strings.Contains(err.Error(), "MASTER_AI_SEED_PROVIDER") {
		t.Errorf("应启动失败：%v", err)
	}
}
