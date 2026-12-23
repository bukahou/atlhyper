package atlhyper_master_v2

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/common/logger/loggertest"
)

// bootstrapToken 测试用占位令牌（⛔ 不是真实令牌）
const bootstrapToken = "atlk_placeholder-not-real-0000000000000000000000000"

func bootstrapConfig(path, clusterID, token string) *config.AppConfig {
	cfg := mainDBConfig(path, mainDBKeyA)
	cfg.Bootstrap = config.ClusterBootstrapConfig{ClusterID: clusterID, AgentToken: token}
	return cfg
}

// 首次启动按环境变量登记集群，Agent 拿同一个令牌就能上报；重启第二次不重复登记。令牌明文不进日志、不进库文件
func TestOpenMainDatabase_BootstrapsFirstCluster(t *testing.T) {
	exported, logs := loggertest.CaptureExport(t)
	path := filepath.Join(t.TempDir(), "master.db")
	ctx := context.Background()

	for start := 1; start <= 2; start++ {
		db, err := openMainDBKeepOpen(t, bootstrapConfig(path, "shop", bootstrapToken))
		if err != nil {
			t.Fatalf("第 %d 次启动：%v", start, err)
		}
		clusters, err := db.Cluster.List(ctx)
		if err != nil || len(clusters) != 1 || clusters[0].ClusterID != "shop" || clusters[0].Name != "shop" {
			t.Fatalf("第 %d 次启动后登记不对：%+v %v", start, clusters, err)
		}
		// 与 Agent 入口的认证同一种查法：令牌 → 哈希 → 登记
		if found, err := db.Cluster.GetByTokenHash(ctx, clustertoken.Hash(bootstrapToken)); err != nil || found == nil || !clustertoken.Matches(bootstrapToken, found.TokenHash) {
			t.Fatalf("第 %d 次启动后令牌应当认得出集群：%+v %v", start, found, err)
		}
		if found, _ := db.Cluster.GetByTokenHash(ctx, clustertoken.Hash(bootstrapToken+"x")); found != nil {
			t.Error("错的令牌不该认得出集群")
		}
		db.Conn.Close()
	}

	if strings.Contains(logs.String(), bootstrapToken) {
		t.Error("令牌明文不能进日志")
	}
	if _, ok := exported.Find("首次登记集群完成"); !ok {
		t.Error("第一次启动应当记一条首次登记的日志")
	}
	if _, ok := exported.Find("已有集群登记，首次登记的设置不起作用"); !ok {
		t.Error("第二次启动应当说明这两个变量不再起作用")
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		content, err := os.ReadFile(filepath.Join(filepath.Dir(path), file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), bootstrapToken) {
			t.Errorf("令牌明文不能进库文件：%s", file.Name())
		}
	}
}

// 集群 ID 写得不合规：启动失败并指出变量名，且不留下建了一半的库
func TestOpenMainDatabase_BootstrapInvalidClusterID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	_, err := openMainDBForTest(t, bootstrapConfig(path, "Shop_1", bootstrapToken))
	if err == nil || !strings.Contains(err.Error(), "MASTER_BOOTSTRAP_CLUSTER_ID") {
		t.Fatalf("应当启动失败并指出变量名：%v", err)
	}
	if strings.Contains(err.Error(), bootstrapToken) {
		t.Error("错误里不能有令牌")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("配置不对时不该先建库：%v", statErr)
	}
}
