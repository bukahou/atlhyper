package atlhyper_master_v2

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
)

const detectionGolden = "testdata/detection_scenarios.golden"

var (
	updateDetection = flag.Bool("update-detection", false, "按现在的代码重写基准文件")
	writeDetection  = flag.String("write-detection", "", "这一次的分数表另写到这个文件（与基准对着看用）")
)

// onlyScenario 只放名字里带这几个字的情形，打出每一步，不与基准比
var onlyScenario = flag.String("scenario", "", "只放名字里带这几个字的检测情形")

// traceRisks 与 -scenario 一起用：每半分钟打出风险最高的几个对象与它们的信号
var traceRisks = flag.Bool("risks", false, "打出放的过程中风险最高的几个对象")

// 各种故障与正常的情形按时间放给主控（真的库与各服务、假时钟），数清该报的报了几个、误报几个、多久才报。
// 分数与基准逐行相同：改了检测之后分数变了会红，对着看是变好还是变坏，确认之后用 -update-detection 重写
//
// 带着竞态检测（-race）时慢几十倍：只放 raceSample 那几个查竞态，全部的分数由不带竞态检测的同一份测试另放一遍来核对
func TestDetectionScenarios(t *testing.T) {
	scenarios := detectionScenarios()
	if raceDetector && *onlyScenario == "" {
		t.Run("score", scoreWithoutRace)
		scenarios = slices.DeleteFunc(scenarios, func(sc detectionScenario) bool { return !slices.Contains(raceSample, sc.name) })
		if len(scenarios) != len(raceSample) {
			t.Errorf("raceSample 里有 %d 个名字，只找到 %d 个情形", len(raceSample), len(scenarios))
		}
	}
	scoreScenarios(t, scenarios, detectionGolden)
}

// raceSample 带竞态检测时放的几个：各种走法各一个
var raceSample = []string{
	"正常的滚动更新", "内存超限，反复重启", "节点失联二十五分钟", "发布卡住，旧副本还在接请求", "每晚的备份任务失败", "错误率突然升到两成",
	"被调用的服务变慢，带慢两层上游", "一次发布带坏三个服务：新版本跑一会儿就退出", "维护时段里的中断", "事件开着时主控重启",
	"事件开着时采集器停了四十分钟", "事件开着时 Agent 失联半小时",
}

// scoreWithoutRace 另起一次不带竞态检测的 go test，放全部情形、与基准逐行比
func scoreWithoutRace(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-race=false", "-count=1", "-run", "^TestDetectionScenarios$", ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// scoreScenarios 放这些情形，分数表与基准文件比
func scoreScenarios(t *testing.T, scenarios []detectionScenario, golden string) {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	defer debug.SetGCPercent(debug.SetGCPercent(400)) // 每一轮都在编解码快照，垃圾多、活的少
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
					for _, l := range out.joins {
						t.Logf("%s %s %s %v", spanText(l.at.Sub(out.broke)), l.subject, l.what, l.detail)
					}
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
	scores = slices.DeleteFunc(scores, func(s detectionScore) bool { return s.sc.name == "" })
	switch board := scoreBoard(t.Name(), scores); {
	case *onlyScenario != "":
		t.Log("\n" + board)
		return
	case raceDetector:
		rowsInDetectionGolden(t, scores, board, golden)
		return
	}
	sameAsDetectionGolden(t, scoreBoard(t.Name(), scores), golden)
}

// noteRisks 上一轮算出来的风险最高的几个
func (p *detectionPlay) noteRisks(now time.Time) {
	if !*traceRisks || p.broke.IsZero() || now.Second()%30 != 0 {
		return
	}
	var parts []string
	for _, r := range p.engine.GetEntityRisks(p.c.id, "r_final", 5) {
		if r.RFinal < 0.02 {
			continue
		}
		var signals []string
		for _, s := range r.Signals {
			signals = append(signals, fmt.Sprintf("%s=%.2f", s.Metric, s.Score))
		}
		parts = append(parts, fmt.Sprintf("%s %.2f %v", r.EntityKey, r.RFinal, signals))
	}
	p.t.Logf("%s 风险：%s", spanText(now.Sub(p.broke)), strings.Join(parts, "；"))
}

// rowsInDetectionGolden 只放了一部分时，合计与列宽对不上：只比放了的那几个情形各自的一行
func rowsInDetectionGolden(t *testing.T, scores []detectionScore, got, golden string) {
	t.Helper()
	raw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	rowOf := func(board, name string) string {
		for line := range strings.Lines(board) {
			if cells := strings.Split(line, " | "); strings.TrimSpace(cells[0]) == name {
				return strings.Join(strings.Fields(line), " ")
			}
		}
		return ""
	}
	for _, s := range scores {
		if want, have := rowOf(string(raw), s.sc.name), rowOf(got, s.sc.name); have == "" || want != have {
			t.Errorf("「%s」与基准不同\n基准：%s\n现在：%s", s.sc.name, want, have)
		}
	}
}

func sameAsDetectionGolden(t *testing.T, got, golden string) {
	t.Helper()
	target := *writeDetection
	if *updateDetection {
		target = golden
	}
	if target != "" {
		if err := os.WriteFile(target, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(golden)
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
