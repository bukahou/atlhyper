package atlhyper_master_v2

import (
	"flag"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
)

const detectionGolden = "testdata/detection_scenarios.golden"

var (
	updateDetection = flag.Bool("update-detection", false, "按现在的代码重写 "+detectionGolden)
	writeDetection  = flag.String("write-detection", "", "这一次的分数表另写到这个文件（与基准对着看用）")
)

// onlyScenario 只放名字里带这几个字的情形，打出每一步，不与基准比
var onlyScenario = flag.String("scenario", "", "只放名字里带这几个字的检测情形")

// 各种故障与正常的情形按时间放给主控（真的库与各服务、假时钟），数清该报的报了几个、误报几个、多久才报。
// 分数与基准逐行相同：改了检测之后分数变了会红，对着看是变好还是变坏，确认之后用 -update-detection 重写
func TestDetectionScenarios(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	defer debug.SetGCPercent(debug.SetGCPercent(400)) // 每一轮都在编解码快照，垃圾多、活的少
	scenarios := slices.Concat(podFaults, trafficFaults, normalScenes, longNormalScenes, gapScenes)
	scores := make([]detectionScore, len(scenarios))
	t.Run("play", func(t *testing.T) { // 里面的几个同时放；都放完才往下走
		for i, sc := range scenarios {
			if !strings.Contains(sc.name, *onlyScenario) {
				continue
			}
			t.Run(sc.name, func(t *testing.T) {
				t.Parallel()
				began := time.Now()
				out := playDetection(t, sc)
				scores[i] = scoreDetection(sc, out)
				if *onlyScenario != "" {
					t.Logf("%s：%s（%v）", sc.name, strings.Join(scores[i].verdicts, "、"), time.Since(began).Round(time.Millisecond))
					for _, l := range out.told {
						t.Logf("%s 通知：%s", spanText(l.at.Sub(out.broke)), l.detail)
					}
				}
			})
		}
	})
	if t.Failed() {
		return
	}
	if *onlyScenario != "" {
		scores = slices.DeleteFunc(scores, func(s detectionScore) bool { return s.sc.name == "" })
		t.Log("\n" + scoreBoard(scores))
		return
	}
	sameAsDetectionGolden(t, scoreBoard(scores))
}

func sameAsDetectionGolden(t *testing.T, got string) {
	t.Helper()
	target := *writeDetection
	if *updateDetection {
		target = detectionGolden
	}
	if target != "" {
		if err := os.WriteFile(target, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(detectionGolden)
	if err != nil {
		t.Fatal(err)
	}
	want, have := strings.Split(string(raw), "\n"), strings.Split(got, "\n")
	for i := range max(len(want), len(have)) {
		w, h := "", ""
		if i < len(want) {
			w = want[i]
		}
		if i < len(have) {
			h = have[i]
		}
		if w != h {
			t.Errorf("第 %d 行与基准不同\n基准：%s\n现在：%s", i+1, w, h)
		}
	}
}
