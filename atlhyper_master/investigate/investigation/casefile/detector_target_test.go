package casefile

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/probe"
)

type fakeProbeTargets struct {
	target     probe.Target
	unverified bool
	err        error
	asked      []string
}

func (f *fakeProbeTargets) ProbeCriteria(_ context.Context, clusterID, host string) (model.ProbeCriteria, error) {
	f.asked = append(f.asked, clusterID+" "+host)
	if f.err != nil {
		return model.ProbeCriteria{}, f.err
	}
	t := f.target
	t.Host = host
	return model.ProbeCriteria{Target: t, ClientErrorUnverified: f.unverified}, nil
}

func detectorIncident(key, target string) *casefiletest.MockIncidentRepo {
	repo := casefiletest.SandboxIncident()
	repo.Incident.Source, repo.Incident.DetectorKey, repo.Incident.DetectorTarget = database.IncidentSourceDetector, key, target
	repo.Incident.Subject, repo.Incident.RootCause = "shop/ingress/web", "shop/ingress/web"
	return repo
}

func detectorContext(t *testing.T, repo *casefiletest.MockIncidentRepo, targets ProbeTargetReader, level int) *prompts.IncidentPromptContext {
	t.Helper()
	e := &Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{}}
	if targets != nil {
		e.ProbeTargets = targets
	}
	ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	return ev.PromptContext(level)
}

// 自带检测「从外面打不开」开的事件：后台分析与深度分析的上下文都写出是哪条检测、检测目标（域名、路径、期望）与判定口径；
// 写在消息里，系统提示词不变
func TestContextHasDetectorTarget(t *testing.T) {
	repo := detectorIncident(string(model.DetectorProbeUnreachable), "shop.example.com")
	targets := &fakeProbeTargets{target: probe.Target{Path: "/healthz", Expect: probe.Expect2xx, IntervalSeconds: 60, FailAfter: 5}}
	pc := detectorContext(t, repo, targets, 0)

	background := prompts.BuildBackgroundPrompt(pc)
	deep := prompts.BuildAnalysisUserPrompt(pc)
	for _, want := range []string{"开立这起事件的自带检测", "从外面打不开", "shop.example.com", "/healthz", "2xx", "每 60 秒",
		"连续 5 次", "10 分钟", "中间失败一次重新计时", "shop/ingress/web"} {
		if !strings.Contains(background.User, want) {
			t.Errorf("后台分析的上下文里应有 %q", want)
		}
		if !strings.Contains(deep, want) {
			t.Errorf("深度分析的上下文里应有 %q", want)
		}
	}
	if strings.Contains(background.User, "3xx") {
		t.Errorf("只认 2xx 时不写 3xx 算打得开：%s", pc.DetectorTarget)
	}
	if strings.Contains(background.System, "shop.example.com") || strings.Contains(prompts.BuildAnalysisPrompt(5, "submit_report", prompts.CodeReading{}, nil), "shop.example.com") {
		t.Error("每起事件不同的内容不进系统提示词")
	}
	if len(targets.asked) != 1 || targets.asked[0] != "c1 shop.example.com" {
		t.Errorf("按事件的集群与域名读探测配置：%v", targets.asked)
	}
	if strings.Contains(pc.DetectorTarget, "query_") {
		t.Errorf("这一节也进后台摘要（没有工具），不写工具名：%s", pc.DetectorTarget)
	}

	// 截到最后一档也留着：检测目标是这起事件最直接的线索
	if last := detectorContext(t, repo, targets, len(truncLevels)); !strings.Contains(prompts.BuildBackgroundPrompt(last).User, "shop.example.com") {
		t.Error("截断时不删检测目标")
	}
}

// 没人填过检查地址、从来没打开成功过的：写明 4xx 不算没打开、也不说明正常；填过的不写这句
func TestDetectorTargetClientErrorUnverified(t *testing.T) {
	repo := detectorIncident(string(model.DetectorProbeUnreachable), "shop.example.com")
	const sentence = "4xx 不算没打开，也不说明它正常"
	if pc := detectorContext(t, repo, &fakeProbeTargets{target: probe.DefaultTarget(""), unverified: true}, 0); !strings.Contains(pc.DetectorTarget, sentence) {
		t.Errorf("应写明 4xx 怎么算：%s", pc.DetectorTarget)
	}
	if pc := detectorContext(t, repo, &fakeProbeTargets{target: probe.DefaultTarget("")}, 0); strings.Contains(pc.DetectorTarget, sentence) ||
		!strings.Contains(pc.DetectorTarget, "其余状态码与没收到回应都算没打开") {
		t.Errorf("照旧的口径：%s", pc.DetectorTarget)
	}
}

// 默认期望（2xx 与 3xx 都算打得开）照写
func TestDetectorTargetDefaultExpect(t *testing.T) {
	repo := detectorIncident(string(model.DetectorProbeUnreachable), "shop.example.com")
	pc := detectorContext(t, repo, &fakeProbeTargets{target: probe.DefaultTarget("")}, 0)
	for _, want := range []string{"2xx 或 3xx", "每 30 秒", "连续 3 次", "路径 /"} {
		if !strings.Contains(pc.DetectorTarget, want) {
			t.Errorf("应有 %q：%s", want, pc.DetectorTarget)
		}
	}
}

// 读不到探测配置：仍写出是哪条检测、哪个域名与恢复口径，并写明路径、期望与门槛这一次没读到（不是没有）
func TestDetectorTargetConfigUnavailable(t *testing.T) {
	repo := detectorIncident(string(model.DetectorProbeUnreachable), "shop.example.com")
	for name, targets := range map[string]ProbeTargetReader{
		"读失败": &fakeProbeTargets{err: errors.New("db down")},
		"没接上": nil,
	} {
		pc := detectorContext(t, repo, targets, 0)
		for _, want := range []string{"从外面打不开", "shop.example.com", "没读到", "10 分钟"} {
			if !strings.Contains(pc.DetectorTarget, want) {
				t.Errorf("%s：应有 %q：%s", name, want, pc.DetectorTarget)
			}
		}
	}
}

// 证书快到期：写出域名的证书与判定口径（剩余天数、回看几天有没有续期）
func TestDetectorTargetCertExpiring(t *testing.T) {
	repo := detectorIncident(string(model.DetectorCertExpiring), "shop.example.com")
	pc := detectorContext(t, repo, &fakeProbeTargets{target: probe.DefaultTarget("")}, 0)
	for _, want := range []string{"证书快到期", "shop.example.com", "不到 7 天", "3 天"} {
		if !strings.Contains(pc.DetectorTarget, want) {
			t.Errorf("应有 %q：%s", want, pc.DetectorTarget)
		}
	}
}

// 不是自带检测开的事件：没有这一节
func TestNoDetectorSectionForOtherIncidents(t *testing.T) {
	repo := casefiletest.SandboxIncident()
	pc := detectorContext(t, repo, &fakeProbeTargets{target: probe.DefaultTarget("")}, 0)
	if pc.DetectorTarget != "" || strings.Contains(prompts.BuildBackgroundPrompt(pc).User, "开立这起事件的自带检测") {
		t.Errorf("系统发现的事件没有这一节：%q", pc.DetectorTarget)
	}
}
