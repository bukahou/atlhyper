//go:build realmac

package realmac

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
)

const clusterID = "real-mac"

// station 照 Station 与主控的协议把机器送来的取走，收下的都记着
type station struct {
	mu      sync.Mutex
	metrics map[string][]point
	logs    []logLine
	program []programPoint // 每个程序用了多少
	refused []string       // 读不懂的
	last    error          // 最近一次取不到是为什么；主控停着的那一阵也算
}

type point struct {
	at    time.Time
	value float64
}

type programPoint struct {
	metric string
	labels map[string]any
	value  float64
}

type logLine struct{ path, text string }

// keepTaking 一直取，直到测试结束；主控重启的那一阵取不到，接着再取
func keepTaking(t *testing.T, master, token string) *station {
	s := &station{metrics: map[string][]point{}}
	gw := gateway.NewMasterGateway(master, clusterID, token, 40*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		pushed := time.Time{}
		for ctx.Err() == nil {
			if time.Since(pushed) > 20*time.Second { // 有快照来，主控才认得这个集群
				if gw.PushSnapshot(ctx, &cluster.ClusterSnapshot{ClusterID: clusterID, FetchedAt: time.Now()}) == nil {
					pushed = time.Now()
				}
			}
			poll, stop := context.WithTimeout(ctx, 20*time.Second)
			batches, err := gw.TakeMachineBatches(poll)
			stop()
			if err != nil {
				s.mu.Lock()
				s.last = err
				s.mu.Unlock()
				time.Sleep(time.Second)
				continue
			}
			receipts := make([]agentproto.MachineReceipt, 0, len(batches))
			for _, b := range batches {
				s.take(b)
				receipts = append(receipts, agentproto.MachineReceipt{ID: b.ID, Outcome: agentproto.OutcomeStored})
			}
			if len(receipts) > 0 {
				_ = gw.SettleMachineBatches(ctx, receipts)
			}
		}
	}()
	return s
}

func (s *station) take(b agentproto.MachineBatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := b.Body
	if b.ContentEncoding == "gzip" {
		zip, err := gzip.NewReader(bytes.NewReader(body))
		if err == nil {
			body, err = io.ReadAll(zip)
		}
		if err != nil {
			s.refused = append(s.refused, b.Signal+"："+err.Error())
			return
		}
	}
	switch b.Signal {
	case agentproto.SignalMetrics:
		request := pmetricotlp.NewExportRequest()
		if err := request.UnmarshalProto(body); err != nil {
			s.refused = append(s.refused, "指标："+err.Error())
			return
		}
		for _, resource := range request.Metrics().ResourceMetrics().All() {
			for _, group := range resource.ScopeMetrics().All() {
				for _, one := range group.Metrics().All() {
					points := pmetric.NewNumberDataPointSlice()
					switch one.Type() {
					case pmetric.MetricTypeGauge:
						points = one.Gauge().DataPoints()
					case pmetric.MetricTypeSum:
						points = one.Sum().DataPoints()
					}
					if points.Len() == 0 {
						continue
					}
					first := points.At(0)
					value := first.DoubleValue()
					if first.ValueType() == pmetric.NumberDataPointValueTypeInt {
						value = float64(first.IntValue())
					}
					for i := range points.Len() {
						if p := points.At(i); strings.HasPrefix(one.Name(), "process.") {
							s.program = append(s.program, programPoint{one.Name(), p.Attributes().AsRaw(), p.DoubleValue()})
						}
					}
					s.metrics[one.Name()] = append(s.metrics[one.Name()], point{first.Timestamp().AsTime(), value})
				}
			}
		}
	case agentproto.SignalLogs:
		request := plogotlp.NewExportRequest()
		if err := request.UnmarshalProto(body); err != nil {
			s.refused = append(s.refused, "日志："+err.Error())
			return
		}
		for _, resource := range request.Logs().ResourceLogs().All() {
			for _, group := range resource.ScopeLogs().All() {
				for _, one := range group.LogRecords().All() {
					path, _ := one.Attributes().Get("log.file.path")
					s.logs = append(s.logs, logLine{path.AsString(), one.Body().AsString()})
				}
			}
		}
	default:
		s.refused = append(s.refused, "多送了 "+b.Signal)
	}
}

func (s *station) got(metric string) []point {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.metrics[metric])
}

func (s *station) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for name := range s.metrics {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// times 这一行来过几次，写着是哪个文件的
func (s *station) times(text string) (n int, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range s.logs {
		if line.text == text {
			n, path = n+1, line.path
		}
	}
	return n, path
}

// complete 从 from 到 to 每十五秒一次的都在，没有重的；中间最多隔 allowed
func (s *station) complete(t *testing.T, from, to time.Time, allowed time.Duration) {
	t.Helper()
	var at []time.Time
	for _, p := range s.got("node_load1") {
		if !p.at.Before(from) && !p.at.After(to) {
			at = append(at, p.at)
		}
	}
	slices.SortFunc(at, time.Time.Compare)
	last, longest := from, time.Duration(0)
	for i, moment := range at {
		if i > 0 && moment.Equal(at[i-1]) {
			t.Errorf("%s 的来了两遍", moment.Format(time.TimeOnly))
		}
		longest, last = max(longest, moment.Sub(last)), moment
	}
	longest = max(longest, to.Sub(last))
	t.Logf("%s 到 %s 有 %d 次，中间最多隔 %s", from.Format(time.TimeOnly), to.Format(time.TimeOnly), len(at), longest.Round(time.Second))
	if longest > allowed {
		t.Errorf("中间隔了 %s，最多应当 %s", longest, allowed)
	}
}
