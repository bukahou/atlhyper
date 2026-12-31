package machineconfig

import (
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
)

// readings 从起来后的 phase 起每隔 every 读一次，读上一小时：每隔 period 触发一次、一次跑 lasts 的定时器，
// 有几次看到它没有在跑、隔得最久的两次之间有多久、触发了几次、其中几次读到过
func readings(every, phase, period, lasts time.Duration) (idle int, longest time.Duration, triggered, seen int) {
	triggers, last := map[time.Duration]bool{}, time.Duration(0)
	for at := phase; at < time.Hour; at += every {
		trigger := at.Truncate(period)
		triggers[trigger] = true
		if at-trigger < lasts {
			continue
		}
		longest, last, idle = max(longest, at-last), at, idle+1
	}
	return idle, max(longest, time.Hour-last), int(time.Hour / period), len(triggers)
}

// 定时器多半落在整点上：读的间隔与它合得上拍子的话，每一次都撞上它正在跑，看不到它跑完，也就说不出成没成。
// 不管 Agent 是哪一秒起来的，都要很快看到一次没有在跑的；一分钟一次的，每一次触发都要读到过
func TestAgent_ScriptsAreNotAlwaysSeenRunning(t *testing.T) {
	c := read2(t, func() ([]byte, error) { return here.Machine(machine.Plan{Revision: "r1"}) })
	every, err := time.ParseDuration(c.Receivers[ReceiverScripts].(map[string]any)["collection_interval"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for _, timer := range []struct{ period, lasts, within time.Duration }{
		{time.Minute, 5 * time.Second, 3 * time.Minute},
		{time.Minute, 30 * time.Second, 8 * time.Minute},
		{time.Minute, 50 * time.Second, 10 * time.Minute},
		{2 * time.Minute, 100 * time.Second, 10 * time.Minute},
		{30 * time.Second, 20 * time.Second, 10 * time.Minute},
		{20 * time.Second, 10 * time.Second, 10 * time.Minute},
		{10 * time.Second, 5 * time.Second, 10 * time.Minute},
		{5 * time.Minute, 4 * time.Minute, 10 * time.Minute},
	} {
		for phase := time.Duration(0); phase < every; phase += time.Second {
			idle, longest, triggered, seen := readings(every, phase, timer.period, timer.lasts)
			if idle == 0 || longest > timer.within {
				t.Errorf("每 %v 一次、一次 %v 的，从第 %v 开始读：一小时里看到没在跑的 %d 次，最久 %v 没有看到过", timer.period, timer.lasts, phase, idle, longest)
				break
			}
			if timer.period >= time.Minute && triggered-seen > 1 { // 起来之前的那一次不算
				t.Errorf("每 %v 一次的，从第 %v 开始读：触发 %d 次，读到 %d 次", timer.period, phase, triggered, seen)
				break
			}
		}
	}
	if perHour := time.Hour / every; perHour > 75 {
		t.Errorf("一小时读 %d 次：读一遍要逐个单元地问 systemd，不能靠读得更勤", perHour)
	}
}
