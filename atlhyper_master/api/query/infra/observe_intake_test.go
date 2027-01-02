package infra

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/model/cluster"
)

func intakeJSON(t *testing.T, intake *cluster.TelemetryIntake, shift time.Duration) string {
	t.Helper()
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Intake: intake}}
	resp := freshnessOf(snap, freshnessNow, loggap.Baseline{})
	if shift != 0 {
		resp = shiftFreshness(resp, shift)
	}
	b, err := json.Marshal(resp.Intake)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 丢了的、没收下的分开给，按链路、日志、指标排，各给合起来的最早与最晚；最近一小时里有过的标出来
func TestFreshness_Intake(t *testing.T) {
	at := func(minutes int) time.Time { return freshnessNow.Add(-time.Duration(minutes) * time.Minute) }
	stamp := func(minutes int) string { return at(minutes).UTC().Format(time.RFC3339) }
	loss := func(signal string, items int64, first, last int) cluster.IntakeLoss {
		return cluster.IntakeLoss{Signal: signal, Items: items, FirstAt: at(first), LastAt: at(last)}
	}
	got := intakeJSON(t, &cluster.TelemetryIntake{
		Lost:     []cluster.IntakeLoss{loss("metrics", 9000, 300, 200), loss("traces", 512, 600, 600)},
		Refused:  []cluster.IntakeLoss{loss("logs", 40, 90, 30), loss("metrics", 7, 95, 50)},
		QueuePct: 65.4, QueueAt: at(1),
	}, 0)
	want := `{"lost":[{"signal":"traces","items":512,"firstAt":"` + stamp(600) + `","lastAt":"` + stamp(600) + `"},{"signal":"metrics","items":9000,"firstAt":"` + stamp(300) + `","lastAt":"` + stamp(200) + `"}],` +
		`"refused":[{"signal":"logs","items":40,"firstAt":"` + stamp(90) + `","lastAt":"` + stamp(30) + `"},{"signal":"metrics","items":7,"firstAt":"` + stamp(95) + `","lastAt":"` + stamp(50) + `"}],` +
		`"lostLastAt":"` + stamp(200) + `","refusedFrom":"` + stamp(95) + `","refusedTo":"` + stamp(30) + `","queuePct":65.4,"queueFilling":true,"recent":true}`
	if got != want {
		t.Errorf("得到 %s\n要   %s", got, want)
	}

	// 都是两小时以前的、队列空着：说得出来，但不算现在的事。集群的时钟慢时各时刻换成主控的
	got = intakeJSON(t, &cluster.TelemetryIntake{Lost: []cluster.IntakeLoss{loss("traces", 512, 125, 125)}, QueueAt: at(1)}, 5*time.Minute)
	want = `{"lost":[{"signal":"traces","items":512,"firstAt":"` + stamp(120) + `","lastAt":"` + stamp(120) + `"}],"refused":[],"lostLastAt":"` + stamp(120) + `","refusedFrom":null,"refusedTo":null,"queuePct":0,"queueFilling":false,"recent":false}`
	if got != want {
		t.Errorf("得到 %s\n要   %s", got, want)
	}

	// 队列的读数旧了（库写不进去，或采集器停了）：说不出现在排了多长
	got = intakeJSON(t, &cluster.TelemetryIntake{QueuePct: 80, QueueAt: at(30)}, 0)
	if want = `{"lost":[],"refused":[],"lostLastAt":null,"refusedFrom":null,"refusedTo":null,"queuePct":null,"queueFilling":false,"recent":false}`; got != want {
		t.Errorf("得到 %s\n要   %s", got, want)
	}
	if got := intakeJSON(t, nil, 0); got != "null" {
		t.Errorf("旧版 Station 不带：%s", got)
	}
}
