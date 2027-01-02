package scenarios

import (
	"testing"
	"testing/synctest"

	"AtlHyper/atlhyper_master/store/database/databasetest"
)

// 台子用的库从 databasetest 取：换一种数据库，同一批情形、同一份对照再跑一遍
func TestFlowRig_OnChosenDatabase(t *testing.T) {
	databasetest.RegisterElsewhere()
	t.Setenv(databasetest.KindVariable, databasetest.ElsewhereKind)
	synctest.Test(t, func(t *testing.T) {
		if r := newFlowRig(t); r.db.Engine.KeptInLocalFile() {
			t.Errorf("点名用 %s，台子开的是 %T", databasetest.ElsewhereKind, r.db.Engine)
		}
	})
}
