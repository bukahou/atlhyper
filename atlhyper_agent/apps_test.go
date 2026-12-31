package agent

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"AtlHyper/atlhyper_agent/embedded"
	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/common/embeddedcollector"
	"AtlHyper/common/norace"
)

// appStation 假的 Station：open 为假时应用的数据都说晚点再送；节点指标一直收
type appStation struct {
	*httptest.Server
	open atomic.Bool

	mu          sync.Mutex
	spans       map[string]int // 每一条各到了几次
	claims      []map[string]any
	nodeBatches []time.Time
}

func newAppStation(t *testing.T) *appStation {
	s := &appStation{spans: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Errorf("不是 gzip：%v", err)
			return
		}
		raw, err := io.ReadAll(body)
		if err != nil {
			return // 程序被停掉时送到一半
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case r.URL.Path == "/v1/metrics":
			s.nodeBatches = append(s.nodeBatches, time.Now())
		case !s.open.Load():
			http.Error(w, "later", http.StatusServiceUnavailable)
			return
		default:
			request := ptraceotlp.NewExportRequest()
			if err := request.UnmarshalProto(raw); err != nil {
				t.Error(err)
				return
			}
			for _, rs := range request.Traces().ResourceSpans().All() {
				s.claims = append(s.claims, rs.Resource().Attributes().AsRaw())
				for _, span := range rs.ScopeSpans().At(0).Spans().All() {
					s.spans[span.Name()]++
				}
			}
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *appStation) got() (spans, twice, nodeBatches int, longestGap time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, times := range s.spans {
		if times > 1 {
			twice++
		}
	}
	for i := 1; i < len(s.nodeBatches); i++ {
		longestGap = max(longestGap, s.nodeBatches[i].Sub(s.nodeBatches[i-1]))
	}
	return len(s.spans), twice, len(s.nodeBatches), longestGap
}

const configFile = "ATLHYPER_TEST_AGENT_CONFIG"

// TestMain 带着配置文件时自己就是那个 Agent：单独一个进程，量得出它自己用了多少内存
func TestMain(m *testing.M) {
	file := os.Getenv(configFile)
	if file == "" {
		os.Exit(m.Run())
	}
	content, err := os.ReadFile(file)
	if err == nil {
		collector, buildErr := embedded.Program.NewCollector(content, embeddedcollector.StopOnSignals)
		if err = buildErr; err == nil {
			err = collector.Run(context.Background())
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// startWithApps 起一个收应用的 Agent，节点指标一秒一次；内存照安装包默认的那一档
func startWithApps(t *testing.T, stationURL string) (collectorconfig.AppParams, *exec.Cmd) {
	t.Helper()
	p := params(t)
	p.StationURL, p.Apps = stationURL, collectorconfig.AppParams{GRPC: freeAddress(t), HTTP: freeAddress(t)}
	size := 1
	if norace.Enabled { // 带着竞态检测要多用几倍的内存：照原来的线，还没有开始送就已经过线，一个都不收
		size = 4
	}
	p.Memory = collectorconfig.MemoryParams{LimitMiB: 307 * size, SpikeLimitMiB: 61 * size}
	content, err := collectorconfig.Render(p)
	if err != nil {
		t.Fatal(err)
	}
	faster := strings.Replace(string(content), "collection_interval: 15s", "collection_interval: 1s", 1)
	if faster == string(content) {
		t.Fatal("没有改成一秒一次")
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte(faster), 0o600); err != nil {
		t.Fatal(err)
	}
	agent := exec.Command(os.Args[0])
	agent.Env = append(os.Environ(), configFile+"="+file, fmt.Sprintf("GOMEMLIMIT=%dMiB", 409*size), "GOMAXPROCS=1")
	var said strings.Builder
	agent.Stderr = &said
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = agent.Process.Kill()
		_ = agent.Wait()
		if t.Failed() {
			t.Logf("它最后说的：%s", said.String()[max(0, said.Len()-3000):])
		}
	})
	return p.Apps, agent
}

func (s *appStation) waitForNode(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, _, batches, _ := s.got(); batches > 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("20 秒没有送来节点指标")
		}
	}
}

func oneSpan(name string) ptraceotlp.ExportRequest {
	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("k8s.pod.ip", "10.9.9.9")
	rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty().SetName(name)
	return ptraceotlp.NewExportRequestFromTraces(td)
}

// Station 停着时应用照常送、都说收下了；它回来之后一条不少、一条不重。应用自己写的地址原样留着
func TestAgent_KeepsAppsWhileTheStationIsAway(t *testing.T) {
	station := newAppStation(t)
	apps, _ := startWithApps(t, station.URL)
	station.waitForNode(t)
	conn, err := grpc.NewClient(apps.GRPC, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := ptraceotlp.NewGRPCClient(conn)
	const total = 300
	for i := range total {
		if i == total/2 {
			raw, err := oneSpan("by http").MarshalProto()
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.Post("http://"+apps.HTTP+"/v1/traces", "application/x-protobuf", strings.NewReader(string(raw)))
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("HTTP：%v %v", resp, err)
			}
			_ = resp.Body.Close()
			station.open.Store(true)
		}
		if _, err := client.Export(t.Context(), oneSpan("span "+strconv.Itoa(i))); err != nil {
			t.Fatalf("第 %d 条：%v", i, err)
		}
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if spans, _, _, _ := station.got(); spans == total+1 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("到了 %d 条，送了 %d 条", spans, total+1)
		}
	}
	if _, twice, _, _ := station.got(); twice > 0 {
		t.Errorf("%d 条到了不止一次", twice)
	}
	for _, resource := range station.claims { // 从机器自己的地址来的：不写是哪个 Pod
		if len(resource) != 1 || resource["k8s.pod.ip"] != "10.9.9.9" {
			t.Fatalf("资源上写着 %v", resource)
		}
	}
}

// 应用两种协议、几 MiB 一个一直不停地送，Station 又收不了：机器自己的指标一秒一份没有断；送不进来的都说得出可以再送
func TestAgent_FloodDoesNotTouchTheNode(t *testing.T) {
	peak := flood(t)
	if !norace.Enabled { // 带着竞态检测要多用几倍的内存，量了不作数：那时由下面那一条在不带的里面量
		underLimit(t, peak)
	}
}

// 同样的狂打，内存没有过线。带着竞态检测跑整套时，上面那一条不量，这一条另外不带着跑
func TestAgent_FloodStaysUnderItsMemory(t *testing.T) {
	if !withoutRace.Rerun(t, "TestAgent_FloodStaysUnderItsMemory") {
		underLimit(t, flood(t))
	}
}

func underLimit(t *testing.T, peak int) {
	t.Helper()
	if peak > 450 {
		t.Errorf("内存到过 %d MiB，容器的上限是 512", peak)
	}
}

// flood 狂打十二秒，返回内存最多用到过多少（MiB）
func flood(t *testing.T) (peak int) {
	t.Helper()
	station := newAppStation(t)
	apps, agent := startWithApps(t, station.URL)
	station.waitForNode(t)

	td := ptrace.NewTraces()
	spans := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()
	for range 11_000 {
		span := spans.AppendEmpty()
		span.SetName("GET /orders")
		for i := range 6 {
			span.Attributes().PutStr("http.request.attribute."+strconv.Itoa(i), strings.Repeat("v", 25))
		}
	}
	request := ptraceotlp.NewExportRequestFromTraces(td)
	raw, err := request.MarshalProto()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var taken, later atomic.Int64
	var senders sync.WaitGroup
	for range 16 {
		senders.Go(func() {
			conn, err := grpc.NewClient(apps.GRPC, grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			client := ptraceotlp.NewGRPCClient(conn)
			for ctx.Err() == nil {
				switch _, err := client.Export(ctx, request); {
				case err == nil:
					taken.Add(1)
				case status.Code(err) == codes.Unavailable:
					later.Add(1)
				case status.Code(err) != codes.DeadlineExceeded && ctx.Err() == nil: // 到点了：两边的钟差一点点
					t.Errorf("gRPC 回 %v", err)
				}
			}
		})
	}
	for range 6 {
		senders.Go(func() {
			for ctx.Err() == nil {
				r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+apps.HTTP+"/v1/traces", strings.NewReader(string(raw)))
				r.Header.Set("Content-Type", "application/x-protobuf")
				resp, err := http.DefaultClient.Do(r)
				if err != nil {
					continue // 正文没有读就回了，写的那一头可能先断
				}
				_ = resp.Body.Close()
				switch resp.StatusCode {
				case http.StatusOK:
					taken.Add(1)
				case http.StatusServiceUnavailable:
					later.Add(1)
				default:
					t.Errorf("HTTP 回 %s", resp.Status)
				}
			}
		})
	}
	senders.Wait()
	_, _, batches, longest := station.got()
	peak = peakAnonymousMiB(t, agent.Process.Pid)
	t.Logf("收下 %d 个，晚点再送 %d 个；机器的 %d 批，最长隔 %s；内存最多 %d MiB", taken.Load(), later.Load(), batches, longest.Round(time.Millisecond), peak)
	if taken.Load() == 0 || later.Load() == 0 {
		t.Error("没有试到满了的时候")
	}
	if batches < 10 || longest > 4*time.Second {
		t.Errorf("机器自己的指标断过：%d 批，最长隔 %s", batches, longest)
	}
	return peak
}

// peakAnonymousMiB 最多用到过多少：去掉程序文件自己映射进来的那些，内存紧时系统随时收得回
func peakAnonymousMiB(t *testing.T, pid int) int {
	t.Helper()
	content, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		t.Fatal(err)
	}
	kib := map[string]int{}
	for line := range strings.Lines(string(content)) {
		if fields := strings.Fields(line); len(fields) == 3 && fields[2] == "kB" {
			kib[strings.TrimSuffix(fields[0], ":")], _ = strconv.Atoi(fields[1])
		}
	}
	return (kib["VmHWM"] - kib["RssFile"]) >> 10
}
