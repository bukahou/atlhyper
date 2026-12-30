package memorytables

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
)

// fakeStore 记下执行过的语句；engines 是库里现在有哪些表，建表、换名照着改
type fakeStore struct {
	sdk.ClickHouseStore
	engines map[string]string
	ran     []string
	busy    bool   // 一直有查询在跑，等不到空当
	refuse  string // 带这几个字的语句执行不了
	inside  bool   // 在 Alone 里
	outside []string
	held    []uint64 // 每问一次内存里还有多少行，给下一个；给完了是 0
}

func (f *fakeStore) QueryRow(context.Context, string, ...any) sdk.Row {
	var rows uint64
	if len(f.held) > 0 {
		rows, f.held = f.held[0], f.held[1:]
	}
	return oneNumber(rows)
}

type oneNumber uint64

func (n oneNumber) Scan(dest ...any) error {
	*dest[0].(*uint64) = uint64(n)
	return nil
}

func (f *fakeStore) Query(context.Context, string, ...any) (sdk.Rows, error) {
	if f.inside {
		return nil, errors.New("独占的时候在查，会一直等自己")
	}
	rows := &tableRows{}
	for name, engine := range f.engines {
		rows.list = append(rows.list, [2]string{name, engine})
	}
	return rows, nil
}

func (f *fakeStore) Exec(_ context.Context, statement string) error {
	if f.refuse != "" && strings.Contains(statement, f.refuse) {
		return errors.New("执行不了")
	}
	f.ran = append(f.ran, statement)
	if !f.inside {
		f.outside = append(f.outside, statement)
	}
	w := strings.Fields(statement)
	switch w[0] + " " + w[1] {
	case "CREATE TABLE":
		f.engines[w[2]] = memoryEngine
	case "EXCHANGE TABLES":
		f.engines[w[2]], f.engines[w[4]] = f.engines[w[4]], f.engines[w[2]]
	case "DROP TABLE":
		delete(f.engines, w[2])
	case "RENAME TABLE":
		f.engines[w[4]] = f.engines[w[2]]
		delete(f.engines, w[2])
	}
	return nil
}

func (f *fakeStore) Alone(_ context.Context, _ time.Duration, do func() error) error {
	if f.busy {
		return errors.New("一直有查询在跑")
	}
	f.inside = true
	defer func() { f.inside = false }()
	return do()
}

type tableRows struct {
	sdk.Rows
	list [][2]string
}

func (r *tableRows) Next() bool { return len(r.list) > 0 }
func (r *tableRows) Scan(dest ...any) error {
	*dest[0].(*string), *dest[1].(*string) = r.list[0][0], r.list[0][1]
	r.list = r.list[1:]
	return nil
}
func (r *tableRows) Close() error { return nil }
func (r *tableRows) Err() error   { return nil }

func collectorTables() map[string]string {
	engines := map[string]string{traceIDsView: "MaterializedView"}
	for _, table := range tables {
		engines[table] = "MergeTree"
	}
	return engines
}

func arranged(t *testing.T, store *fakeStore, hold time.Duration) *Keeper {
	t.Helper()
	k := NewKeeper(store, hold)
	if err := k.Arrange(context.Background()); err != nil {
		t.Fatal(err)
	}
	return k
}

// 搭上再拆掉，和原来一样；重复搭什么也不做
func TestArrange_ThereAndBack(t *testing.T) {
	store := &fakeStore{engines: collectorTables()}
	arranged(t, store, time.Minute)
	for _, table := range tables {
		if store.engines[table] != memoryEngine || store.engines[table+StoreSuffix] != "MergeTree" {
			t.Errorf("%s：前面 %q、后面 %q", table, store.engines[table], store.engines[table+StoreSuffix])
		}
	}
	if len(store.outside) > 0 {
		t.Errorf("改表时没有和查询错开：%q", store.outside)
	}
	done := len(store.ran)
	arranged(t, store, time.Minute) // 换一个进程再来
	if len(store.ran) != done {
		t.Errorf("已经搭好了又做了 %q", store.ran[done:])
	}
	arranged(t, store, 0)
	for _, table := range tables {
		if store.engines[table] != "MergeTree" || store.engines[table+StoreSuffix] != "" {
			t.Errorf("拆掉之后 %s：前面 %q、后面 %q", table, store.engines[table], store.engines[table+StoreSuffix])
		}
	}
}

// 拆之前先落盘，视图先拿掉、最后重建并把中间漏的补上
func TestArrange_Order(t *testing.T) {
	store := &fakeStore{engines: collectorTables()}
	arranged(t, store, time.Minute)
	store.ran = nil
	arranged(t, store, 0)
	at := func(part string) int {
		return slices.IndexFunc(store.ran, func(s string) bool { return strings.HasPrefix(s+" ", part+" ") })
	}
	order := []string{"DROP VIEW IF EXISTS " + traceIDsView, "OPTIMIZE TABLE " + tracesTable, "DROP TABLE " + tracesTable, "RENAME TABLE " + tracesTable + StoreSuffix, "CREATE MATERIALIZED VIEW " + traceIDsView, "INSERT INTO " + traceIDsTable}
	for i, step := range order {
		if at(step) < 0 || i > 0 && at(step) < at(order[i-1]) {
			t.Errorf("第 %d 步 %q 在 %d：%q", i+1, step, at(step), store.ran)
		}
	}
}

func TestSteps(t *testing.T) {
	const table, back = "otel_logs", "otel_logs" + StoreSuffix
	for name, c := range map[string]struct {
		engines  map[string]string
		inMemory bool
		first    string // 头一句；空 = 什么都不用做
		missing  bool
	}{
		"采集器还没有建":  {map[string]string{}, true, "", true},
		"刚建好":      {map[string]string{table: "MergeTree"}, true, "CREATE TABLE " + back, false},
		"搭好了":      {map[string]string{table: "Buffer", back: "MergeTree"}, true, "", false},
		"不留，也没有搭过": {map[string]string{table: "MergeTree"}, false, "", false},
		"不留了":      {map[string]string{table: "Buffer", back: "MergeTree"}, false, "OPTIMIZE TABLE " + table, false},
		"建了没换完":    {map[string]string{table: "MergeTree", back: "Buffer"}, true, "DROP TABLE " + back, false},
		"拆到一半":     {map[string]string{back: "MergeTree"}, false, "RENAME TABLE " + back, false},
		"拆到一半又要留":  {map[string]string{back: "MergeTree"}, true, "RENAME TABLE " + back, false},
	} {
		got, ok := steps(c.engines, table, c.inMemory)
		if ok == c.missing || (len(got) == 0) != (c.first == "") || len(got) > 0 && !strings.HasPrefix(got[0], c.first) {
			t.Errorf("%s：%q %v，头一句要 %q", name, got, ok, c.first)
		}
	}
}

// 到点才落；等不到空当先不落，拖得太久就不等了；落不了的下一次再试
func TestRound_FlushesWhenDue(t *testing.T) {
	store := &fakeStore{engines: collectorTables()}
	k := NewKeeper(store, time.Minute)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	k.now = func() time.Time { return now }
	k.started = now
	flushed := func() int {
		n := 0
		for _, s := range store.ran {
			if strings.HasPrefix(s, "OPTIMIZE TABLE") {
				n++
			}
		}
		store.ran = nil
		return n
	}
	ctx := context.Background()
	k.round(ctx)
	if n := flushed(); n != 0 {
		t.Fatalf("刚搭好就落了 %d 张", n)
	}
	now = now.Add(59 * time.Second)
	k.round(ctx)
	if n := flushed(); n != 0 {
		t.Errorf("没到点落了 %d 张", n)
	}
	now = now.Add(time.Second)
	k.round(ctx)
	if n := flushed(); n != len(tables) || len(store.outside) > 0 {
		t.Errorf("到点落了 %d 张，没有错开的 %q", n, store.outside)
	}

	now, store.busy = now.Add(time.Minute), true
	k.round(ctx)
	if n := flushed(); n != 0 {
		t.Errorf("一直有查询在跑还落了 %d 张", n)
	}
	now, store.refuse = now.Add(overdue+time.Second), "otel_logs"
	k.round(ctx)
	if n := flushed(); n != len(tables)-2 { // otel_logs 与 otel_logs_machines 落不了
		t.Errorf("拖得太久之后落了 %d 张", n)
	}
	now, store.refuse = now.Add(lookEvery), ""
	k.round(ctx)
	if n := flushed(); n != 2 {
		t.Errorf("只该再试没落成的两张，落了 %d 张", n)
	}
}

// 表一张张出现：出现一张搭一张
func TestRound_TablesAppearLater(t *testing.T) {
	store := &fakeStore{engines: map[string]string{"otel_logs": "MergeTree"}}
	k := NewKeeper(store, time.Minute)
	k.started = k.now()
	k.round(context.Background())
	if store.engines["otel_logs"] != memoryEngine || len(k.flushed) != 1 {
		t.Fatalf("%v", store.engines)
	}
	for name, engine := range collectorTables() {
		if store.engines[name] == "" {
			store.engines[name] = engine
		}
	}
	k.round(context.Background())
	if len(k.flushed) != len(tables) {
		t.Errorf("搭好了 %d 张", len(k.flushed))
	}
}

// ClickHouse 停之前：采集器还在往里写就接着落，连着两次是空的才算落完；没有内存表时什么都不做
func TestDrain(t *testing.T) {
	store := &fakeStore{engines: collectorTables()}
	arranged(t, store, time.Minute)
	store.ran, store.held = nil, []uint64{40, 0, 7, 0, 0}
	if err := Drain(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if len(store.held) != 0 || len(store.ran) != 2*len(tables) {
		t.Errorf("还剩 %v 没问，落了 %d 次，要 %d", store.held, len(store.ran), 2*len(tables))
	}
	store.held = []uint64{5, 5, 5, 5}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := Drain(ctx, store); err == nil {
		t.Error("一直落不完也说落完了")
	}
	plain := &fakeStore{engines: collectorTables(), held: []uint64{9}}
	if err := Drain(context.Background(), plain); err != nil || len(plain.ran) != 0 {
		t.Errorf("没有内存表：%v %q", err, plain.ran)
	}
}
