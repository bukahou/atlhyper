//go:build realstore

package storetest

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	ingressquery "AtlHyper/atlhyper_station/repository/ch/query/ingress"
)

// 每一种查询在真的 ClickHouse 上跑一遍：能执行、读得进来、读得回送进去的
func TestQueriesOnRealStore(t *testing.T) {
	fakes := newFakes()
	client, _ := startStack(t, serveFakes(t, fakes))
	keeper := arrangeMemory(t, client) // 与 Station 里一样，新到的先在内存里：每一种查询都要两边一起读得到
	began := time.Now()
	sendTraces(t, began)
	sendLogs(t, began)
	sendMetrics(t, began)
	sendProbes(t, began)
	playIngress(t, fakes)

	noted := &failures{ClickHouseClient: client}
	slo := ingressquery.NewSLOQueryRepository(noted, traefikBackends{})
	// 指标最多攒 15 秒写一批；node-exporter 的几个增量要有两份以上的样本
	waitFor(t, "入口的数一直没有到齐", 90*time.Second, func() bool {
		items, _, err := slo.ListIngressSLO(context.Background(), time.Hour)
		var total int64
		for _, it := range items {
			total += it.TotalRequests
		}
		return err == nil && total >= 447
	})
	if err := keeper.Flush(context.Background()); err != nil { // 前一半到盘上，后面送的留在内存里
		t.Fatal(err)
	}
	sendMetrics(t, time.Now().Add(time.Minute)) // 只看最近一两分钟的那几个查询：再送一份刚采的
	sendMachines(t, time.Now().Add(time.Minute))
	sendMachineApps(t, began)
	sendMiddleware(t, began)
	sendUsualEvicted(t, began)
	time.Sleep(20 * time.Second)
	now := time.Now()
	t.Run("入口", func(t *testing.T) {
		checkIngress(t, slo, now)
		checkIngressScrapes(t, checkquery.NewStoredDataRepository(noted))
	})
	t.Run("按小时存的历史", func(t *testing.T) { checkHistoryHours(t, noted, now) })
	t.Run("不在 K8s 里的机器", func(t *testing.T) { checkMachines(t, noted) })
	t.Run("外面的机器上的应用", func(t *testing.T) { checkMachineApps(t, noted) })
	t.Run("中间件", func(t *testing.T) { checkMiddleware(t, noted) })
	t.Run("中间件的曲线", func(t *testing.T) { checkMiddlewareHistory(t, noted) })
	t.Run("Redis 平时淘汰多少", func(t *testing.T) { checkUsualEvicted(t, noted) })
	t.Run("谁在用中间件", func(t *testing.T) { checkMiddlewareCalls(t, noted) })
	t.Run("采样与转发", func(t *testing.T) { checkSampling(t, noted, now) })
	t.Run("节点最近一段时间的数", func(t *testing.T) { checkNodeRecent(t, noted) })

	listed := calls(noted, now)
	names := make([]string, 0, len(listed))
	for name := range listed {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			for i, c := range listed[name] {
				noted.seen = nil
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				got, err := c.run(ctx)
				cancel()
				if err != nil {
					t.Errorf("第 %d 种调法：%v", i+1, err)
				}
				for _, f := range noted.seen {
					t.Errorf("第 %d 种调法，这条查询没有跑成：%s", i+1, f)
				}
				if c.empty == "" && err == nil && isEmpty(reflect.ValueOf(got)) {
					t.Errorf("第 %d 种调法：什么都没有读回来 %+v", i+1, got)
				}
			}
		})
	}
}

// isEmpty 一个数据都没有：零值、空的列表，或里面每一样都是空的
func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Pointer, reflect.Interface:
		return v.IsNil() || isEmpty(v.Elem())
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			// 查了哪一段、一格多长这些不是读回来的
			if f.IsExported() && !strings.Contains(strings.ToLower(f.Name), "step") && f.Name != "Scheme" && f.Type != reflect.TypeFor[time.Time]() && !isEmpty(v.Field(i)) {
				return false
			}
		}
		return true
	default:
		return v.IsZero()
	}
}

var _ repository.BackendNameSource = traefikBackends{}
