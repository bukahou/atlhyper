package atlhyper_master_v2

import (
	"flag"
	"testing"
	"time"
)

// Agent 默认十秒送一份快照，遥测三十秒才查一次：同一份服务读数会连着送到三遍。平时为了快，没动静的一段按三十秒一份放，
// 「读数有多旧」就看不出来；这里从头到尾都按十秒一份放

const (
	tenGolden = "testdata/detection_random_ten.golden"
	// tenFixed 全程十秒一份放的一小批：上游照常而这个服务一个请求都没有的、几层一起变差的、什么事都没有的
	tenFixed = "7,24,47,82"
)

// randomTen 与 -seeds 一起用：从头到尾十秒一份快照
var randomTen = flag.Bool("ten", false, "随机情形从头到尾按十秒一份快照放")

func TestRandomScenarios_TenSeconds(t *testing.T) {
	if *randomSeeds != "" || withoutRace.Rerun(t, "TestRandomScenarios_TenSeconds") {
		return
	}
	if results := playSeeds(t, seedRange(t, tenFixed), liveStep); !t.Failed() {
		sameAsDetectionGolden(t, randomBoard(results, true), tenGolden)
	}
}

// slowestStep 没动静的一段隔多久一份快照
func slowestStep() time.Duration {
	if *randomTen {
		return liveStep
	}
	return steadyStep
}

var tenSecondsScenes = []detectionScenario{
	{
		name: "上游照常，下游一个请求都没有，十秒一份", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "orders"), within: 8 * time.Minute, tell: true, toldWithin: 15 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("orders").rate = steps(p.broke, 1, 0)
			p.live(time.Hour)
			p.heal()
			p.live(40 * time.Minute)
		},
	},
}
