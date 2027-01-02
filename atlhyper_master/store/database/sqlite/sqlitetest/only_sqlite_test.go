package sqlitetest

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// anotherDriver 别的数据库的驱动，连不上任何东西
type anotherDriver struct{}

func (anotherDriver) Open(string) (driver.Conn, error) { return nil, errors.New("连不上") }

func init() { sql.Register("another-for-test", anotherDriver{}) }

// 占住写锁、退回旧版本这两样别的数据库没有：拿着别的库来要时跳过那条测试，不去碰那个库
func TestSQLiteOnly_SkipsOnAnotherDatabase(t *testing.T) {
	conn, err := sql.Open("another-for-test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for name, ask := range map[string]func(t *testing.T){
		"HoldWriteLock": func(t *testing.T) { HoldWriteLock(t, conn) },
		"UpgradeFrom":   func(t *testing.T) { UpgradeFrom(t, &database.DB{Conn: conn}, 1, nil) },
	} {
		skipped := false
		t.Run(name, func(t *testing.T) {
			defer func() { skipped = t.Skipped() }()
			ask(t)
		})
		if !skipped {
			t.Errorf("%s：没有跳过", name)
		}
	}
	// 对照：SQLite 的照做
	HoldWriteLock(t, Open(t).Conn)()
	if t.Skipped() {
		t.Error("SQLite 的不该跳过")
	}
}
