package wiring

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/backup"
	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/engines" // 登记认得的那几种数据库
	"AtlHyper/atlhyper_master/store/database/repo"
)

// OpenMainDatabase 打开主库（迁移、种子）、设置凭据加密密钥、把旧密钥加密的凭据改用当前密钥重新加密、首次启动时登记集群。
// 返回实际打开的库路径（复发日志库放在它旁边）；失败时已打开的连接会关掉
func OpenMainDatabase(cfg *config.AppConfig) (*database.DB, string, error) {
	first, err := firstClusterFrom(cfg.Bootstrap) // 写得不对时在建库之前就失败
	if err != nil {
		return nil, "", err
	}
	options, err := repoOptions(cfg)
	if err != nil {
		return nil, "", err
	}
	engine, err := database.EngineFor(cfg.Database.Type)
	if err != nil {
		return nil, "", fmt.Errorf("failed to init database: %w", err)
	}
	if err := checkSignInConfig(cfg, engine); err != nil {
		return nil, "", err
	}
	dbPath := ""
	if engine.KeptInLocalFile() {
		dbPath = resolveDBPath(cfg.Database.Path)
		if err := refuseUnfinishedRestore(dbPath); err != nil {
			return nil, "", err
		}
	}
	db, err := database.NewDatabase(database.Config{
		Type:          cfg.Database.Type,
		Path:          dbPath,
		DSN:           cfg.Database.DSN,
		BeforeMigrate: func() error { return backUpBeforeUpgrade(engine, dbPath) },
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to init database: %w", err)
	}
	if err := prepareStoredSecrets(cfg, db, engine.Dialect(), options); err != nil {
		db.Conn.Close()
		return nil, "", err
	}
	if err := registerFirstCluster(context.Background(), db, engine.Dialect(), first); err != nil {
		db.Conn.Close()
		return nil, "", err
	}
	log.Info("数据库初始化完成", "type", cfg.Database.Type)
	if cfg.SMTP.Given() {
		log.Info("发件设置由部署配置给（MASTER_SMTP_*），网页上只能看", "host", cfg.SMTP.Host, "port", cfg.SMTP.Port, "from", cfg.SMTP.From)
	}
	return db, dbPath, nil
}

// keepBeforeUpgrade 自动留备份的做法（测试里换掉）
var keepBeforeUpgrade = backup.KeepBeforeUpgrade

// backUpBeforeUpgrade 已有的库要升级表结构时先自动留一份备份；没留成就不升级（启动失败），错误里写明原因与怎么办。
// 不由本程序备份的数据库没有这一步
func backUpBeforeUpgrade(engine database.Engine, dbPath string) error {
	if !engine.KeptInLocalFile() {
		return nil
	}
	program, err := backup.CurrentProgram()
	if err != nil {
		return err
	}
	started := time.Now()
	taken, err := keepBeforeUpgrade(context.Background(), dbPath, program)
	if err != nil {
		return fmt.Errorf("这一版要升级库的表结构，升级前先留一份备份，没留成，所以没有升级（库没有动过；给数据卷腾出空间后再启动，或换回原来的版本）: %w", err)
	}
	if taken != nil {
		log.Info("升级表结构之前已备份库：要退回旧版本时先用它还原", "dir", taken.Dir, "size", backup.FormatBytes(taken.Manifest.TotalBytes()),
			"schemaVersion", taken.Manifest.Files[0].SchemaVersion, "duration", time.Since(started).Round(time.Millisecond).String())
	}
	return nil
}

// refuseUnfinishedRestore 上次还原换到一半（被断电或强行杀掉）时启动失败：
// 这时原来的库可能已经挪走、备份还没放上来，照常打开会在原位建一个空库
func refuseUnfinishedRestore(dbPath string) error {
	unfinished, err := backup.UnfinishedRestore(dbPath)
	if err != nil {
		log.Warn("没能查看有没有换到一半的还原", "dir", filepath.Dir(dbPath), "err", err)
		return nil
	}
	if unfinished == "" {
		return nil
	}
	return fmt.Errorf("上次还原换到一半：原来的库在 %s。再跑一次 restore（会先退回去再重新还原），之后再启动主控",
		filepath.Join(filepath.Dir(dbPath), unfinished))
}

// prepareStoredSecrets 设置加密密钥并注入仓库，再把旧密钥加密的（及历史明文的）凭据改用当前密钥重新加密
func prepareStoredSecrets(cfg *config.AppConfig, db *database.DB, dialect database.Dialect, options []repo.Option) error {
	// 凭据加密：MASTER_ENCRYPTION_KEY 负责加密，旧密钥只用于解密。
	// JWT 密钥排在最后一把旧密钥：此前的加密密钥由它派生，已存数据在重新加密前仍要能读出
	previousKeys := append(append([]string{}, cfg.Encryption.PreviousKeys...), cfg.JWT.SecretKey)
	if err := repo.SetEncryptionKeys(cfg.Encryption.Key, previousKeys...); err != nil {
		return fmt.Errorf("failed to set encryption keys: %w", err)
	}

	repo.Init(db, dialect, options...)

	// 先核对密钥与库是否匹配（不匹配启动失败）：重新加密之前做，免得把旧密钥时代的凭据改用错的密钥加密
	discard := cfg.Encryption.DiscardUndecryptable
	keyCheck, err := repo.CheckEncryptionKey(context.Background(), db, dialect, repo.KeyCheckOptions{DiscardUndecryptable: discard})
	if err != nil {
		return fmt.Errorf("failed to verify encryption key: %w", err)
	}
	log.Info("加密密钥与库核对通过", "outcome", keyCheck.Outcome, "probedSecrets", keyCheck.Probed)
	logKeyDiscard(keyCheck, discard != "")

	// 用旧密钥加密的（及历史明文的）凭据改用当前密钥重新加密；之后再启动时各项都是 0
	rekeyReport, err := repo.RekeyStoredSecrets(context.Background(), db, dialect)
	if err != nil {
		return fmt.Errorf("failed to re-encrypt stored secrets: %w", err)
	}
	for _, storeName := range slices.Sorted(maps.Keys(rekeyReport)) {
		counts := rekeyReport[storeName]
		log.Info("凭据重新加密", "store", storeName, "rotated", counts.Rotated, "plaintext", counts.Plaintext, "undecryptable", counts.Undecryptable)
		if counts.Undecryptable > 0 {
			log.Warn("有凭据用哪把密钥都解不开，读取时按未填写处理：请在界面上重新填写", "store", storeName, "count", counts.Undecryptable)
		}
	}

	// 只在升级后的第一次启动做事：几个模型填的是同一把密钥的，合成一条
	merged, err := repo.MergeSameAIKeys(context.Background(), db, dialect)
	if err != nil {
		return fmt.Errorf("failed to merge ai keys: %w", err)
	}
	if merged > 0 {
		log.Info("相同的模型密钥已合成一条，用着它们的模型照旧", "merged", merged)
	}
	return nil
}

// logKeyDiscard 按 MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE 清掉了凭据时逐个存储写清各几条（⛔ 不写内容）；
// 设着开关而这次核对通过、什么都没清时提醒去掉
func logKeyDiscard(keyCheck repo.KeyCheckResult, discardSet bool) {
	if keyCheck.Outcome != repo.KeyCheckDiscarded {
		if discardSet {
			log.Warn("设着 MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE，但这次密钥与库核对通过，什么都没清；可以去掉这个设置", "outcome", keyCheck.Outcome)
		}
		return
	}
	for _, storeName := range slices.Sorted(maps.Keys(keyCheck.Discarded)) {
		log.Warn("按 MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE 清掉了解不开的凭据，请在界面上重新填写", "store", storeName, "count", keyCheck.Discarded[storeName])
	}
	log.Warn("已用当前密钥重写加密密钥校验值；MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE 可以去掉（它只对那一次有效，留着也不会再清）")
}
