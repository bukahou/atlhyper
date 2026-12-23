package config

import (
	"errors"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
)

// ClusterBootstrapConfig 首次启动时登记哪个集群、它的 Agent 用哪枚令牌（安装包用：主控与 Agent 从同一处拿到同一枚）。
// 只在从来没有登记过集群时起作用；之后换令牌、删登记都在「设置 → 集群」里做，这两个变量不再起作用。
// 两个都不给 = 不做首次登记
type ClusterBootstrapConfig struct {
	ClusterID  string `env:"MASTER_BOOTSTRAP_CLUSTER_ID"`  // 与 Agent 的 AGENT_CLUSTER_ID 同一个值
	AgentToken string `env:"MASTER_BOOTSTRAP_AGENT_TOKEN"` // 与 Agent 的 AGENT_MASTER_TOKEN 同一个值。⛔ 凭证：无默认值，不得写入日志与错误
}

// Enabled 是否给了首次登记的集群
func (c ClusterBootstrapConfig) Enabled() bool { return c.ClusterID != "" }

// trimmed 去掉两侧空白：从文件或 Secret 注入的值常带换行，Agent 一侧也会去掉
func (c ClusterBootstrapConfig) trimmed() ClusterBootstrapConfig {
	return ClusterBootstrapConfig{ClusterID: strings.TrimSpace(c.ClusterID), AgentToken: strings.TrimSpace(c.AgentToken)}
}

// validate 两个要一起给，令牌的形状要与签发的一样；⛔ 错误里不带令牌
func (c ClusterBootstrapConfig) validate() []error {
	if c.ClusterID == "" && c.AgentToken == "" {
		return nil
	}
	if c.ClusterID == "" || c.AgentToken == "" {
		return []error{errors.New("MASTER_BOOTSTRAP_CLUSTER_ID / MASTER_BOOTSTRAP_AGENT_TOKEN: 首次登记集群要两个一起给，只给了一个")}
	}
	if _, err := clustertoken.FromPlaintext(c.AgentToken); err != nil {
		return []error{fmt.Errorf("MASTER_BOOTSTRAP_AGENT_TOKEN: %w", err)}
	}
	return nil
}
