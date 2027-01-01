package enricher

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// programsSource 只答「谁在用」
type programsSource struct {
	usage metrics.ProgramUsage
	err   error
	asked []command.QueryMetricsParams
}

func (s *programsSource) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	s.asked = append(s.asked, q.(command.QueryMetricsParams))
	if s.err != nil {
		return s.err
	}
	raw, err := json.Marshal(s.usage)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// 整台最高的那一格是谁，不是平均最多的；说不出的写为什么，⛔ 不写成没有
func TestResourceEvidence_WhoUses(t *testing.T) {
	round := time.Date(2030, 1, 1, 0, 10, 0, 0, time.UTC)
	usage := metrics.ProgramUsage{Reported: true, Alive: true, Lists: []metrics.ProgramList{{
		Resource: metrics.ProgramCPU, StepSeconds: 30, Times: []time.Time{round, round.Add(30 * time.Second)}, Total: []float64{40, 90},
		Rows: []metrics.ProgramRow{
			{Kind: metrics.ProgramService, Unit: "shop", Values: []float64{40, 20}},
			{Kind: metrics.ProgramTimer, Unit: "cron", Program: "backup.py", Values: []float64{0, 60}},
			{Kind: metrics.ProgramPods, Values: []float64{0, 10}},
		},
	}}}
	for name, c := range map[string]struct {
		src  *programsSource
		want string
	}{
		"有":          {&programsSource{usage: usage}, "backup.py（在 cron 里） 60.0%、shop 20.0%、所有的 Pod 合起来 10.0%"},
		"Agent 还不会报": {&programsSource{usage: metrics.ProgramUsage{Alive: true}}, "拿不到（这台的 Agent 还不会报，要更新）"},
		"什么都没有报":     {&programsSource{}, "拿不到（这几分钟这台什么都没有报）"},
		"没有答上来":      {&programsSource{err: errors.New("断了")}, "拿不到（"},
	} {
		nodes := []nodeResource{{node: "node-1", missing: "x"}, {missing: "认不出"}}
		fillPrograms(context.Background(), c.src, "c1", nodes, round, round.Add(time.Hour))
		text := (&resourceEvidence{nodes: nodes, nodeFrom: round, to: round}).renderNodes(time.UTC)
		if !strings.Contains(text, c.want) || strings.Count(text, "谁在用") != 1 {
			t.Errorf("%s：\n%s", name, text)
		}
		if len(c.src.asked) != 1 || c.src.asked[0].StartTime != "2030-01-01T00:05:00Z" || c.src.asked[0].EndTime != "2030-01-01T00:15:00Z" {
			t.Errorf("%s 问的是起点前后各 5 分钟：%+v", name, c.src.asked)
		}
	}
}
