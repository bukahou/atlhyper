package cluster

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/log"
)

// 每分钟的数另外上报，收下后放回各行；行自己编码时不带（页面的接口直接给这些行）
func TestServiceMinutes_RoundTrip(t *testing.T) {
	at := time.Date(2026, 1, 5, 9, 0, 30, 0, time.UTC)
	minutes, logs := []apm.MinuteStats{{Start: at.Unix() - 30, Count: 3, Errors: 1, SumNs: 9}}, []log.MinuteCount{{Start: at.Unix() - 30, Count: 2}}
	sent := &OTelSnapshot{APMServicesAt: at, APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "prod", Minutes: minutes}, {Namespace: "shop", Name: "cart"}},
		LogsSummary: &log.Summary{ServiceErrorsAt: at, ServiceErrors: []log.ServiceErrorCount{{Namespace: "shop", Service: "checkout", Environment: "prod", Count: 2, Minutes: logs}}}}
	sent.PackMinutes()
	raw, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	if rows, _ := json.Marshal(sent.APMServices); strings.Contains(string(rows), `"n":3`) {
		t.Errorf("给页面的行不该带每分钟的数：%s", rows)
	}
	got := &OTelSnapshot{}
	if err := json.Unmarshal(raw, got); err != nil {
		t.Fatal(err)
	}
	got.UnpackMinutes()
	if !got.APMServicesAt.Equal(at) || !reflect.DeepEqual(got.APMServices[0].Minutes, minutes) || got.APMServices[1].Minutes != nil {
		t.Errorf("服务：%v %+v", got.APMServicesAt, got.APMServices)
	}
	if !got.LogsSummary.ServiceErrorsAt.Equal(at) || !reflect.DeepEqual(got.LogsSummary.ServiceErrors[0].Minutes, logs) {
		t.Errorf("错误日志：%+v", got.LogsSummary)
	}
	old := &OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout"}}}
	old.PackMinutes()
	if old.ServiceMinutes != nil {
		t.Error("一行都没带时不报这一份")
	}
	old.UnpackMinutes()
}
