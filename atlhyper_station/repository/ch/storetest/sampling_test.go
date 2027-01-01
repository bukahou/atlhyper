//go:build realstore

package storetest

import (
	"context"
	"slices"
	"testing"
	"time"

	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	tracequery "AtlHyper/atlhyper_station/repository/ch/query/trace"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/apm"
	"AtlHyper/model/machine"
)

// checkSampling 只送来一成链路的服务按比例乘回去，全送来的一个都不多；应用自己数过请求的，对得出送来了几成
func checkSampling(t *testing.T, client sdk.ClickHouseClient, now time.Time) {
	t.Helper()
	ctx := context.Background()
	services, err := tracequery.NewTraceQueryRepository(client).ListServices(ctx, time.Hour, "", "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]apm.APMService{}
	for _, s := range services {
		if machine.IsOutside(s.Namespace) {
			continue
		}
		seen[s.Name] = s
	}
	for name, want := range map[string]struct{ spans, estimated int64 }{"catalog": {40, 400}, service: {40, 40}, "payment": {40, 40}} {
		s := seen[name]
		if got := s.EstimatedRequests(); s.SpanCount != want.spans || got < want.estimated-1 || got > want.estimated+1 {
			t.Errorf("%s：收到 %d 个、算成 %d 个，要 %d、%d", name, s.SpanCount, got, want.spans, want.estimated)
		}
	}
	report, err := checkquery.NewConformanceRepository(client).CheckConformance(ctx, now.Add(-time.Hour), now.Add(time.Minute), service)
	if err != nil {
		t.Fatal(err)
	}
	report = slices.DeleteFunc(report, func(r apm.ServiceConformance) bool { return machine.IsOutside(r.Namespace) }) // 外面的机器上有一个同名的
	if len(report) != 1 || report[0].Metered == nil || report[0].Metered.Requests <= report[0].Metered.Spans || report[0].Metered.Spans != 40 {
		t.Errorf("应用自己数的请求没有与链路对上：%+v", report)
	}
}
