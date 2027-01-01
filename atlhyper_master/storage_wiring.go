// storage_wiring.go 装配主控：存储，与谁能连进来。

package atlhyper_master

import (
	"context"

	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
)

// storageParts 收下的快照、发给 Station 的指令与库放在哪
type storageParts struct {
	store  datahub.Store
	bus    mq.CommandBus
	db     *database.DB
	dbPath string // 复发日志库放在它旁边
}

// openStorage 最先造的三样：之后每一段都要从里面读写
func openStorage(cfg *config.AppConfig) (storageParts, error) {
	// 初始化 Store (数据存储)
	store := datahub.NewStore(datahub.Config{
		HeartbeatExpire:   cfg.DataHub.HeartbeatExpire,
		SnapshotRetention: cfg.DataHub.SnapshotRetention,
	})
	log.Info("Store 初始化完成")

	// 初始化 CommandBus (消息队列)
	bus := mq.NewCommandBus()
	log.Info("CommandBus 初始化完成")

	// 初始化 Database（打开、迁移、核对凭据加密密钥、重新加密）
	db, dbPath, err := wiring.OpenMainDatabase(cfg)
	if err != nil {
		return storageParts{}, err
	}

	return storageParts{store: store, bus: bus, db: db, dbPath: dbPath}, nil
}

// accessParts 谁能连进来：成员的登录、成员接的外部程序、不在 K8s 里的机器
type accessParts struct {
	sessions      *session.Manager
	programs      *programaccess.ProgramAccess
	machines      *machines.Service
	accountMail   *accountmail.Mailer
	localAccounts *localaccounts.LocalAccounts
}

// newAccess 本地账号最后造：停用、改密码时要能作废会话与外部程序的连接，还要能寄信
func newAccess(cfg *config.AppConfig, data storageParts) (accessParts, error) {
	// 网页登录的会话：短期访问令牌 + 可轮换的刷新令牌（会话记在库里，退出、停用即时作废）；本地账号与配置里的第一个管理员
	sessions := wiring.NewSessions(cfg, data.db)
	log.Info("登录会话初始化完成", "accessTTL", cfg.Session.AccessTTL.String(),
		"idleTimeout", cfg.Session.IdleTimeout.String(), "maxLifetime", cfg.Session.MaxLifetime.String())
	programs, err := wiring.NewProgramAccess(context.Background(), cfg, data.db, programaccess.DocumentTransport{})
	if err != nil {
		return accessParts{}, err
	}
	outside, err := wiring.NewMachines(context.Background(), data.db, data.store)
	if err != nil {
		return accessParts{}, err
	}
	accountMail := wiring.NewAccountMail(cfg, data.db)
	localAccounts, err := wiring.NewLocalAccounts(context.Background(), cfg, data.db, sessions, programs, accountMail)
	if err != nil {
		data.db.Conn.Close()
		return accessParts{}, err
	}

	return accessParts{sessions: sessions, programs: programs, machines: outside, accountMail: accountMail, localAccounts: localAccounts}, nil
}
