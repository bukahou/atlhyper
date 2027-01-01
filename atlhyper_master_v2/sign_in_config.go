package atlhyper_master_v2

import (
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/auth/session"
)

// checkSignInConfig 本地账号、外部登录、外部程序几处的配置写没写对，在打开库之前看：打开库就会升级表结构，升完才报错的话，
// 改不对又想换回旧版本已经不行。
//
// 规则在各个模块与身份内核里，这里不另写一份：拿一个空的内存库把它们装配一遍，装得起来就是写对了。
// 装配不读写库、不连上游
func checkSignInConfig(cfg *config.AppConfig) error {
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return fmt.Errorf("核对登录的配置: %w", err)
	}
	defer conn.Close()
	db := &database.DB{Conn: conn}
	repo.Init(db, sqlite.NewDialect())
	programs, err := programaccess.NewProgramAccess(programAccessConfig(cfg, db, programaccess.DocumentTransport{}))
	if err != nil {
		return err
	}
	if _, err := localaccounts.NewLocalAccounts(localAccountsConfig(cfg, db, session.NewSessionManager(session.Config{}, db.AuthSessions), programs, newAccountMail(cfg, db))); err != nil {
		return err
	}
	if !cfg.OIDC.Enabled() {
		return nil
	}
	_, err = externallogin.NewExternalLogin(externalLoginConfig(cfg, db, nil, nil, nil))
	return externalLoginProblem(err)
}
