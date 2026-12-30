package machine

import (
	"reflect"
	"strings"
	"testing"
)

// 写出去的读得回来；另一版写的，认不得的跳过、说得出来，认得的照样有
func TestPlan(t *testing.T) {
	plan := Plan{Revision: "ab12", Logs: LogsAll, Docker: true, Apps: true, Files: []string{"/var/log/a=b.log", "/var/log/日志 x.log"}, Program: "4.1.0-abc"}
	if got, err := ParsePlan(plan.Encode()); err != nil || !reflect.DeepEqual(got, plan) {
		t.Errorf("%+v %v", got, err)
	}
	newer, err := ParsePlan("revision=r9\nlogs=errors\nkafka=true\ndocker=true\nfile=/var/log/a.log\n")
	if want := (Plan{Revision: "r9", Logs: LogsOff, Docker: true, Files: []string{"/var/log/a.log"}, Unknown: []string{"logs=errors", "kafka"}}); err != nil || !reflect.DeepEqual(newer, want) {
		t.Errorf("主控新、机器旧：%+v %v", newer, err)
	}
	older, err := ParsePlan("revision=r1\nlogs=warning\n") // 早先的主控不说带着哪一版
	if want := (Plan{Revision: "r1", Logs: LogsWarning}); err != nil || !reflect.DeepEqual(older, want) {
		t.Errorf("主控旧、机器新：%+v %v", older, err)
	}
	for _, text := range []string{"", "<html>\nlogs=all\n", strings.Repeat("x", 100)} {
		if _, err := ParsePlan(text); err == nil {
			t.Errorf("%q 不是一份「收什么」", text)
		}
	}
}
