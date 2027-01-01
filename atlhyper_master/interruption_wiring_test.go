package atlhyper_master

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/wiring"
)

// 主控接上的来源：库里存一条维护时段，时段里出的问题就认得出；通知管道的仓库一样不缺（漏接的一项平时不报错，只是不生效）
func TestInterruptionWiring(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	now := time.Now().UTC().Truncate(time.Second)
	start, end := now.Add(-time.Minute), now.Add(time.Hour)
	if err := db.MaintenanceWindows.Create(context.Background(), &database.MaintenanceWindow{Name: "换交换机", Kind: database.MaintenanceOnce,
		StartsAt: &start, EndsAt: &end, Enabled: true, CreatedBy: "alice"}, 10); err != nil {
		t.Fatal(err)
	}
	store := memory.NewMemoryStore(time.Hour, time.Hour)
	sources := wiring.InterruptionSources(db, store, nil)
	got, err := sources.Expect(context.Background(), aiops.InterruptionQuery{ClusterID: "c1", Subject: "shop/service/checkout",
		Signal: aiops.SignalAnyOther, BrokeAt: now, State: aiops.InterruptionDown, Now: now})
	if err != nil || got == nil || got.Kind != aiops.ExpectedKindWindow || !got.Until.Equal(end) {
		t.Errorf("时段里出的问题要认得出：%+v, %v", got, err)
	}
	kinds := map[string]bool{}
	for _, s := range sources {
		kinds[s.Kind()] = true
	}
	if !kinds[aiops.ExpectedKindRollout] || !kinds[aiops.ExpectedKindWindow] {
		t.Errorf("两种来源都要接上：%v", kinds)
	}

	engine := core.NewEngine(core.EngineConfig{Store: store, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline, IncidentRepo: db.AIOpsIncident})
	repos := reflect.ValueOf(wiring.NotifyPipelineRepos(db, engine))
	for i := range repos.NumField() {
		if repos.Field(i).IsNil() {
			t.Errorf("通知管道没接上 %s", repos.Type().Field(i).Name)
		}
	}
}
