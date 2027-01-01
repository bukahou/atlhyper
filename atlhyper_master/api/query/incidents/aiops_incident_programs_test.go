package incidents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	"AtlHyper/model/metrics"
)

// fakeProgramUsage 每台机器各答各的；没有写的答「没有答上来」
type fakeProgramUsage struct {
	mu    sync.Mutex
	asked []string
	by    map[string]metrics.ProgramUsage
	errs  map[string]error
}

func (f *fakeProgramUsage) ProgramUsage(_ context.Context, _, host string, from, to time.Time) (metrics.ProgramUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, fmt.Sprintf("%s %s–%s", host, from.UTC().Format("15:04"), to.UTC().Format("15:04")))
	if err := f.errs[host]; err != nil {
		return metrics.ProgramUsage{}, err
	}
	return f.by[host], nil
}

// usageOf 一样东西两格：第二格整台最高，那时 backup.py 用得最多；整段平均最多的是 postgresql
func usageOf(at time.Time, resources ...metrics.ProgramResource) metrics.ProgramUsage {
	out := metrics.ProgramUsage{Reported: true, Alive: true}
	for _, r := range resources {
		out.Lists = append(out.Lists, metrics.ProgramList{Resource: r, StepSeconds: 60, Times: []time.Time{at, at.Add(time.Minute)}, Total: []float64{40, 80}, Rows: []metrics.ProgramRow{
			{Kind: metrics.ProgramService, Unit: "postgresql", Values: []float64{36, 24}},
			{Kind: metrics.ProgramService, Unit: "cron", Program: "backup.py", Values: []float64{0, 50}},
		}})
	}
	return out
}

func sayUsage(items []model.IncidentUsage) string {
	var lines []string
	for _, it := range items {
		var who []string
		for _, p := range it.Programs {
			who = append(who, strings.TrimSpace(fmt.Sprintf("%s %.0f", p.Name, p.Value)))
		}
		lines = append(lines, fmt.Sprintf("%s %s %s %s %.0f [%s] %s–%s", it.Host, it.Resource, it.State, it.Span, it.Total, strings.Join(who, ", "), it.From[11:16], it.To[11:16]))
	}
	return strings.Join(lines, "\n")
}

func TestGetIncidentPrograms(t *testing.T) {
	start := time.Date(2026, 12, 5, 5, 0, 0, 0, time.UTC)
	now := start.Add(2 * time.Hour)
	node := func(name, metric string, at time.Time) aiops.MemberSignal {
		return aiops.MemberSignal{EntityKey: "_cluster/node/" + name, Metric: metric, FirstSeen: at, LastSeen: at}
	}
	filling := func(kind, target string) aiops.IncidentDetail {
		return aiops.IncidentDetail{Incident: aiops.Incident{Subject: aiops.EntityKey(aiops.ClusterScope, kind, target), Detector: &aiops.IncidentDetector{Key: aiops.DetectorDiskFilling, Target: target}}}
	}
	usage := &fakeProgramUsage{
		by: map[string]metrics.ProgramUsage{
			"node-1":         usageOf(start, metrics.ProgramCPU, metrics.ProgramMemory, metrics.ProgramWrite),
			"node-old":       {Alive: true},
			"node-off":       {Alive: true, Off: true},
			"node-gone":      {},
			"node-v1":        usageOf(start, metrics.ProgramCPU, metrics.ProgramMemory),
			"machine/nas-1":  usageOf(start, metrics.ProgramWrite),
			"machine/mac-1":  usageOf(start, metrics.ProgramCPU, metrics.ProgramMemory),
			"machine/node-1": usageOf(start, metrics.ProgramWrite),
		},
		errs: map[string]error{"node-slow": context.DeadlineExceeded, "node-far": &agentquery.AgentError{Code: command.CodeInvalidParams}},
	}
	for name, c := range map[string]struct {
		detail  aiops.IncidentDetail
		signals []aiops.MemberSignal
		want    []string
		asked   []string
	}{
		"CPU：看开始前后整台最高的那一格，最高那一格里谁多谁在前": {
			signals: []aiops.MemberSignal{node("node-1", "psi_cpu", start), node("node-1", "cpu_usage", start.Add(time.Minute))},
			want:    []string{"node-1 cpu ok peak 80 [backup.py 50, postgresql 24] 04:45–05:15"},
			asked:   []string{"node-1 04:55–05:05"},
		},
		"内存与磁盘各说各的，早的在前": {
			signals: []aiops.MemberSignal{node("node-1", "disk_usage", start.Add(10*time.Minute)), node("node-1", "node.memory", start)},
			want:    []string{"node-1 memory ok peak 80 [backup.py 50, postgresql 24] 04:45–05:15", "node-1 write ok before 60 [postgresql 30, backup.py 25] 04:10–05:25"},
			asked:   []string{"node-1 04:10–05:10", "node-1 04:55–05:05"},
		},
		"外面的机器的盘快满了：看开始之前一小时谁在写": {
			detail: filling(aiops.EntityMachineDisk, "nas-1/data"),
			want:   []string{"nas-1 write ok before 60 [postgresql 30, backup.py 25] 04:00–05:15"},
			asked:  []string{"machine/nas-1 04:00–05:00"},
		},
		"节点的数据盘": {
			detail: filling(aiops.EntityNodeDisk, "node-1/var/lib"),
			want:   []string{"node-1 write ok before 60 [postgresql 30, backup.py 25] 04:00–05:15"},
			asked:  []string{"node-1 04:00–05:00"},
		},
		"说不出的各写为什么": {
			signals: []aiops.MemberSignal{node("node-old", "cpu_usage", start), node("node-gone", "cpu_usage", start), node("node-v1", "psi_io", start), node("node-slow", "cpu_usage", start)},
			want: []string{"node-old cpu agent_old peak 0 [] 04:45–05:15", "node-gone cpu no_data peak 0 [] 04:45–05:15",
				"node-v1 disk not_counted peak 0 [] 04:45–05:15", "node-slow cpu failed peak 0 [] 04:45–05:15"},
		},
		"自己关掉的不说":      {signals: []aiops.MemberSignal{node("node-off", "cpu_usage", start)}, asked: []string{"node-off 04:55–05:05"}},
		"Station 还不认得": {signals: []aiops.MemberSignal{node("node-far", "cpu_usage", start)}, want: []string{"node-far cpu station_old peak 0 [] 04:45–05:15"}},
		"外面的 Mac：没有读写": {detail: filling(aiops.EntityMachineDisk, "mac-1/"), want: []string{"mac-1 write not_counted before 0 [] 04:00–05:15"}, asked: []string{"machine/mac-1 04:00–05:00"}},
		"与用量无关的不问": {
			signals: []aiops.MemberSignal{node("node-1", "node_down", start), {EntityKey: "shop/pod/web-1", Metric: "memory_usage", FirstSeen: start}, {EntityKey: "shop/service/web", Metric: "apm_p99_latency", FirstSeen: start}},
			asked:   []string{},
		},
		"刚开始的不问还没到的时刻": {
			signals: []aiops.MemberSignal{node("node-1", "cpu_usage", now.Add(-time.Minute))},
			want:    []string{"node-1 cpu ok peak 80 [backup.py 50, postgresql 24] 06:44–07:00"},
			asked:   []string{"node-1 06:54–07:00"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			usage.asked = nil
			c.detail.ID, c.detail.ClusterID, c.detail.StartedAt = "inc-1", "c1", start
			engine := &signalEngine{chainEngine: chainEngine{detail: &c.detail}, signals: c.signals}
			snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{{NodeName: "nas-1"}, {NodeName: "mac-1", Platform: "darwin"}}}}
			q := NewAIOpsQuery(&querytest.MockStoreForK8s{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, engine, nil, nil)
			q.Evidence = EvidenceSources{Programs: usage}
			out, err := q.GetIncidentPrograms(context.Background(), "inc-1", now)
			if err != nil {
				t.Fatal(err)
			}
			if got := sayUsage(out.Items); got != strings.Join(c.want, "\n") {
				t.Errorf("说的是\n%s\n应为\n%s", got, strings.Join(c.want, "\n"))
			}
			slices.Sort(usage.asked)
			if c.asked != nil && !slices.Equal(usage.asked, c.asked) {
				t.Errorf("问了 %v，应为 %v", usage.asked, c.asked)
			}
		})
	}

	q := NewAIOpsQuery(nil, &signalEngine{}, nil, nil)
	if _, err := q.GetIncidentPrograms(context.Background(), "inc-0", now); !errors.Is(err, model.ErrIncidentNotFound) {
		t.Errorf("没有这起事件：%v", err)
	}
}
