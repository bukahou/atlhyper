package machine

import (
	"strings"
	"testing"
	"time"
)

func TestUpdateReport_ReadBack(t *testing.T) {
	for _, want := range []UpdateReport{{"a1", UpdateDownloading, ""}, {"a1", UpdateReplacing, ""}, {"a1", UpdateDone, ""}, {"a1", UpdateFailed, ReasonNotReaching}} {
		if got, ok := ParseUpdateReport(want.Encode()); !ok || got != want {
			t.Errorf("%+v 读回来是 %+v", want, got)
		}
	}
	// 机器上写的可以是任何东西
	for _, bad := range []string{"", "a1", "a1 ", "xyz done", "a1 finished", "a1 done exited", "a1 failed", "a1 failed because", "a1 failed no_answer", "a1 failed exited more", strings.Repeat("a", 33) + " done"} {
		if got, ok := ParseUpdateReport(bad); ok {
			t.Errorf("%q 当成了 %+v", bad, got)
		}
	}
}

// 没有这几样的报告照旧：没有要换过、本地编的
func TestReport_UpdateLines(t *testing.T) {
	plain := Report{Revision: "r1"}.Encode()
	for _, key := range []string{"built=", "updater=", "update=", "system=", "model="} {
		if strings.Contains(plain, "\n"+key) {
			t.Errorf("没有也写了 %s", key)
		}
	}
	full := Report{Revision: "r1", Built: time.Unix(1767088800, 0), Updater: UpdaterOff, Update: UpdateReport{"a1", UpdateFailed, ReasonExited}}.Encode()
	for _, line := range []string{"built=1767088800", "updater=off", "update=a1 failed exited"} {
		if !strings.Contains(full, "\n"+line+"\n") {
			t.Errorf("缺 %s：%s", line, full)
		}
	}
}

func TestPlan_Update(t *testing.T) {
	p, err := ParsePlan(Plan{Revision: "r1", Logs: LogsOff, Update: "ab12"}.Encode())
	if err != nil || p.Update != "ab12" || len(p.Unknown) != 0 {
		t.Errorf("%+v %v", p, err)
	}
	if p, _ = ParsePlan("revision=r1\nupdate=rm -rf\n"); p.Update != "" || len(p.Unknown) != 1 {
		t.Errorf("不像编号的也收：%+v", p)
	}
}
