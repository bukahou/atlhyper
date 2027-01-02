package database_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
)

// openedFor 记下每次打开是不是为了升级表结构，关没关
type openedFor struct {
	database.Engine
	forMigration []bool
	conns        []*sql.DB
}

func (e *openedFor) Open(cfg database.Config) (*sql.DB, error) {
	conn, err := e.Engine.Open(cfg)
	e.forMigration, e.conns = append(e.forMigration, cfg.ForMigration), append(e.conns, conn)
	return conn, err
}

// 升级表结构可能很久：不是本机一个文件的另开一组连接来做，做完关掉；本机一个文件的就用平常的那一组
func TestNewDatabase_MigratesOnItsOwnConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	for _, c := range []struct {
		kind string
		cfg  database.Config
		want []bool
	}{
		{"sqlite", database.Config{Path: path}, []bool{false}},
		{databasetest.ElsewhereKind, database.Config{DSN: databasetest.ElsewhereDSN(path)}, []bool{false, true}},
	} {
		engine, err := database.EngineFor(c.kind)
		if err != nil {
			t.Fatal(err)
		}
		opened := &openedFor{Engine: engine}
		c.cfg.Type = "opened-for-" + c.kind
		database.RegisterEngine(c.cfg.Type, opened)
		db, err := database.NewDatabase(c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(opened.forMigration, c.want) {
			t.Errorf("%s：各次打开是不是为了升级表结构 %v，应是 %v", c.kind, opened.forMigration, c.want)
		}
		if err := db.Conn.Ping(); err != nil || db.Conn != opened.conns[0] {
			t.Errorf("%s：给回的不是平常用的那一组（%v）", c.kind, err)
		}
		if len(opened.conns) > 1 && opened.conns[1].Ping() == nil {
			t.Errorf("%s：升级用的那一组没有关", c.kind)
		}
		_ = db.Close()
	}
}
