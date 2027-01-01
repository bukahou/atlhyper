package atlhyper_master_v2

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/clustertoken"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// firstClusterFrom 把首次登记的配置换成要写的一行；没配时返回 nil。显示名先用集群 ID，之后可以在页面上改
func firstClusterFrom(cfg config.ClusterBootstrapConfig) (*database.Cluster, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	if err := model.ValidateClusterID(cfg.ClusterID); err != nil {
		return nil, fmt.Errorf("MASTER_BOOTSTRAP_CLUSTER_ID: %w", err)
	}
	token, err := clustertoken.FromPlaintext(cfg.AgentToken)
	if err != nil {
		return nil, fmt.Errorf("MASTER_BOOTSTRAP_AGENT_TOKEN: %w", err)
	}
	issuedAt := time.Now()
	return &database.Cluster{ClusterID: cfg.ClusterID, Name: cfg.ClusterID,
		TokenHash: token.Hash, TokenPrefix: token.Prefix, TokenIssuedAt: &issuedAt}, nil
}

// registerFirstCluster 从来没有登记过集群时登记这一个（安装包装完，Agent 拿同一枚令牌就能上报）；已有登记时什么都不改。
// ⛔ 令牌的明文与哈希都不写日志
func registerFirstCluster(ctx context.Context, db *database.DB, dialect database.Dialect, cluster *database.Cluster) error {
	if cluster == nil {
		return nil
	}
	outcome, err := repo.RegisterFirstCluster(ctx, db, dialect, cluster)
	if err != nil {
		return fmt.Errorf("首次登记集群: %w", err)
	}
	switch outcome {
	case repo.FirstClusterRegistered:
		log.Info("首次登记集群完成", "cluster", cluster.ClusterID)
	case repo.FirstClusterDoneBefore:
		log.Warn("以前有过的集群登记被删掉了，不再自动登记：要重新接入请在「设置 → 集群」里登记并签发令牌", "cluster", cluster.ClusterID)
	default:
		log.Info("已有集群登记，首次登记的设置不起作用", "cluster", cluster.ClusterID)
	}
	return nil
}
