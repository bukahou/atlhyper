// last_run_logs.go 初步看法不能调工具：容器起不来、反复重启、被终止时，它上一次运行最后的几行日志先读好一起交给它，原因多半就写在里面
package investigation

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/model/cluster"
)

const (
	maxLastRunContainers = 2 // 最多读几个容器（最近结束的在前）
	lastRunLines         = 30
	maxLastRunRunes      = 1500            // 每个容器最多多少字，留末尾
	lastRunLogsTimeout   = 5 * time.Second // 一共最多等多久：读不到照样写初步看法
)

// ToolInvoker 调一次 AI 工具（toolbase.Base 满足）。经它读日志：权限、敏感上限、审计、换掉凭据，与深入调查里模型自己读时是同一处
type ToolInvoker interface {
	Invoke(ctx context.Context, caller toolbase.Caller, call toolbase.Call) (*toolbase.Result, error)
}

// SetTools 接上 AI 工具：初步看法的材料带上容器上一次运行的日志（不接时没有这一节）
func (e *Enricher) SetTools(t ToolInvoker) { e.tools = t }

// lastRun 一个容器要读哪一次运行的日志；text 是读到的末尾，failed 为没读到
type lastRun struct {
	namespace, pod, container string
	previous                  bool // 读上一次运行的；假 = 退出后没有再起来，读这一次的
	at                        time.Time
	text                      string
	failed                    bool
}

// brokenRuns 事件的 Pod 里结束过、起不来的容器，最近结束的在前
func brokenRuns(pods []*cluster.Pod) []lastRun {
	var out []lastRun
	for _, pod := range pods {
		for i := range pod.Containers {
			c := &pod.Containers[i]
			run := lastRun{namespace: pod.Summary.Namespace, pod: pod.Summary.Name, container: c.Name}
			switch {
			case c.RestartCount > 0 && c.LastTerminationReason != "":
				run.previous = true
				run.at, _ = c.LastTerminatedAt()
			case c.State == "terminated" && c.StateReason != "Completed":
			default:
				continue
			}
			out = append(out, run)
		}
	}
	slices.SortStableFunc(out, func(a, b lastRun) int { return b.at.Compare(a.at) })
	return out[:min(len(out), maxLastRunContainers)]
}

// readLastRuns 读好这几个容器的日志；到了 lastRunLogsTimeout 还没读完的当作没读到，不等
func (e *Enricher) readLastRuns(ctx context.Context, ev *incidentEvidence) []lastRun {
	if e.tools == nil || e.analysisAllow == nil {
		return nil
	}
	runs := brokenRuns(snapshotIncidentPods(ev.snapshot, ev.entities))
	if len(runs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lastRunLogsTimeout)
	defer cancel()
	type answer struct {
		i    int
		text string
		err  error
	}
	answers := make(chan answer, len(runs))
	for i, run := range runs {
		go func() {
			text, err := e.readRunLog(ctx, ev.incident.ClusterID, ev.incident.ID, run)
			answers <- answer{i, text, err}
		}()
		runs[i].failed = true
	}
	for range runs {
		select {
		case a := <-answers:
			if a.err != nil {
				log.Warn("初步看法：没读到容器上一次运行的日志", "incident", ev.incident.ID, "pod", runs[a.i].pod, "container", runs[a.i].container, "err", a.err)
				continue
			}
			runs[a.i].text, runs[a.i].failed = a.text, false
		case <-ctx.Done():
			log.Warn("初步看法：容器上一次运行的日志没等到", "incident", ev.incident.ID, "waited", lastRunLogsTimeout.String())
			return runs
		}
	}
	return runs
}

func (e *Enricher) readRunLog(ctx context.Context, clusterID, incidentID string, run lastRun) (string, error) {
	params, err := json.Marshal(map[string]any{"action": "get_logs", "kind": "Pod", "namespace": run.namespace, "name": run.pod, "container": run.container, "tail_lines": lastRunLines, "previous": run.previous})
	if err != nil {
		return "", err
	}
	res, err := e.tools.Invoke(ctx, toolbase.Caller{Actor: toolbase.SystemActor(e.analysisLevel), Channel: toolbase.ChannelAnalysis, Allow: e.analysisAllow,
		Via: toolbase.ViaIncident(incidentID), TimeZone: e.displayZone()}, toolbase.Call{ClusterID: clusterID, Name: "query_cluster", Params: string(params)})
	if err != nil {
		return "", err
	}
	return res.ForModel, nil
}

// renderLastRuns 交给初步看法的一节；没有这样的容器为空串
func renderLastRuns(runs []lastRun) string {
	parts := make([]string, len(runs))
	for i, run := range runs {
		which := "上一次运行"
		if !run.previous {
			which = "这一次运行（已经退出，没有再起来）"
		}
		text := strings.TrimSpace(run.text)
		switch {
		case run.failed:
			text = "（没读到，不是没有日志）"
		case text == "":
			text = "（这一次运行没有输出日志）"
		default:
			if r := []rune(text); len(r) > maxLastRunRunes {
				text = "…（前面的已截掉）" + string(r[len(r)-maxLastRunRunes:])
			}
		}
		parts[i] = fmt.Sprintf("Pod %s/%s 的容器 %s，%s最后的日志：\n%s", run.namespace, run.pod, run.container, which, text)
	}
	return strings.Join(parts, "\n\n")
}
