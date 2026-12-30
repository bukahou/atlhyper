// Package machineintake 把不在 K8s 里的机器送来的数据交给同一个 Pod 里的采集器。
//
// 采集器为它单独开两个只听本机的接收口（配置见 atlhyper_station/collectorconfig 的 machines.go、machine_apps.go）：机器自己的一个，
// 机器上的应用的一个。是哪台机器写在请求头里，由采集器写进每条数据。机器的指标原样转交，不解析；日志（logshape）与应用的（appshape）先整理过。
package machineintake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/logshape"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

// CollectorAddress 采集器收机器数据的口：只听本机，Pod 外面连不到
const CollectorAddress = "127.0.0.1:4319"

// 是哪台机器：采集器从这几个请求头里取
const (
	HeaderHost = "X-AtlHyper-Machine-Host" // 库里的主机标识（machine.HostID）
	HeaderName = "X-AtlHyper-Machine-Name"
	HeaderID   = "X-AtlHyper-Machine-Id"
)

const (
	// forwardTimeout 一批最多等采集器多久。它的队列满了会挡住；主控那边最多等 25 秒
	forwardTimeout = 10 * time.Second
	// appForwardTimeout 应用的等得短：它的队满了，不能让一起取来的机器指标迟迟没有回执
	appForwardTimeout = 3 * time.Second
	readyTimeout      = time.Second
	// forwardAtOnce 同时交几批
	forwardAtOnce = 4
	// rememberedBatches 每台机器记住最近交出去的几批。机器一次只送一批，重送的一定是最近的那一两批
	rememberedBatches = 32
)

var log = logger.Module("MachineIntake")

type digest = [sha256.Size]byte

// Forwarder 交给采集器，并认出重送的
type Forwarder struct {
	machines string // 采集器的两个口（主机:端口）：收机器自己的、收应用的
	fromApps string
	client   *http.Client

	logs  *logshape.Limits
	apps  map[string]appKind // agentproto.SignalApp* →
	names serviceNames

	now func() time.Time // 每分钟的上限按它算在哪一分钟里

	mu     sync.Mutex
	recent map[string][]digest // 机器编号 → 最近收下的几批，新的在后
}

// NewForwarder machines、apps 是采集器的两个口（主机:端口）：收机器自己的、收机器上的应用的
func NewForwarder(machines, apps string) *Forwarder {
	return &Forwarder{machines: machines, fromApps: apps, client: &http.Client{}, logs: logshape.NewLimits(), apps: newAppKinds(), now: time.Now, recent: map[string][]digest{}}
}

// Ready 采集器的那个口开着没有。没装遥测、采集器是旧的、正在重启时没有：这时不去取，Master 就知道现在接不了
func (f *Forwarder) Ready(ctx context.Context) bool {
	dialer := net.Dialer{Timeout: readyTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", f.machines)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Forward 把取来的几批都交给采集器，各自怎样了
func (f *Forwarder) Forward(ctx context.Context, batches []agentproto.MachineBatch) []agentproto.MachineReceipt {
	receipts := make([]agentproto.MachineReceipt, len(batches))
	slots := make(chan struct{}, forwardAtOnce)
	var wg sync.WaitGroup
	for i, b := range batches {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			receipts[i] = agentproto.MachineReceipt{ID: b.ID, Outcome: f.forward(ctx, b)}
		})
	}
	wg.Wait()
	return receipts
}

// forward 交一批。已经收下过、回执没送到、机器又送了一遍的，不再交第二次：库里会多出一份一样的
func (f *Forwarder) forward(ctx context.Context, b agentproto.MachineBatch) string {
	h := sha256.New()
	_, _ = io.WriteString(h, b.Signal+"\n"+b.ContentEncoding+"\n")
	_, _ = h.Write(b.Body)
	key := digest(h.Sum(nil))
	if f.stored(b.MachineID, key) {
		return agentproto.OutcomeStored
	}
	stored := func() { f.remember(b.MachineID, key) }
	address, path, patience := f.machines, b.Signal, forwardTimeout
	shape := f.shapeLogs
	kind, fromApp := f.apps[b.Signal]
	if fromApp {
		address, path, patience = f.fromApps, kind.name, appForwardTimeout
		shape = func(b *agentproto.MachineBatch) (func(), string) { return f.shapeApps(kind, b) }
	}
	if fromApp || b.Signal == agentproto.SignalLogs {
		undo, outcome := shape(&b)
		switch outcome {
		case agentproto.OutcomeStored: // 一条要收的都没有
			stored()
			return outcome
		case "":
		default:
			return outcome
		}
		defer func() {
			if !f.stored(b.MachineID, key) {
				undo()
			}
		}()
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+"/v1/"+path, bytes.NewReader(b.Body))
	if err != nil {
		return agentproto.OutcomeRefused // 种类写得不成样子
	}
	req.Header.Set("Content-Type", b.ContentType)
	if b.ContentEncoding != "" {
		req.Header.Set("Content-Encoding", b.ContentEncoding)
	}
	req.Header.Set(HeaderHost, machine.HostID(b.MachineName))
	req.Header.Set(HeaderName, b.MachineName)
	req.Header.Set(HeaderID, b.MachineID)
	resp, err := f.client.Do(req)
	if err != nil {
		log.Debug("采集器没收下机器的数据，稍后再送", "machine", b.MachineName, "err", err)
		return agentproto.OutcomeLater
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusOK:
		stored()
		return agentproto.OutcomeStored
	case retryable(resp.StatusCode):
		return agentproto.OutcomeLater
	}
	log.Warn("采集器不收机器的这一批", "machine", b.MachineName, "signal", b.Signal, "bytes", len(b.Body), "status", resp.StatusCode)
	return agentproto.OutcomeRefused
}

// shapeLogs 日志整理过再交：按认得的几样重写，超过上限的不收。outcome 不为空时这一批到此为止；没有交成的要 undo
func (f *Forwarder) shapeLogs(b *agentproto.MachineBatch) (undo func(), outcome string) {
	now := f.now()
	if b.ContentType != protobufType {
		return nil, agentproto.OutcomeRefused // 官方采集器送的都是这一种
	}
	batch, err := logshape.Read(b.Body, b.ContentEncoding, now)
	if err != nil {
		log.Warn("机器送来的一批日志读不懂，不收", "machine", b.MachineName, "bytes", len(b.Body))
		return nil, agentproto.OutcomeRefused
	}
	undo, later := f.logs.Admit(b.MachineID, b.MachineName, &batch, now)
	switch {
	case later:
		return nil, agentproto.OutcomeLater
	case len(batch.Records) == 0:
		return nil, agentproto.OutcomeStored
	}
	if b.Body, err = batch.Encode(); err != nil {
		undo()
		return nil, agentproto.OutcomeRefused
	}
	b.ContentEncoding = ""
	return undo, ""
}

const protobufType = "application/x-protobuf"

// MachineLogDrops 最近一小时里各台机器有多少日志超过上限、没有收
func (f *Forwarder) MachineLogDrops() []machine.LogDrop { return f.logs.Drops(f.now()) }

// retryable 采集器说现在收不了、晚点可以的几种（OTLP/HTTP 规定的那四个）；其余再送也一样
func retryable(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (f *Forwarder) stored(machineID string, key digest) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.recent[machineID], key)
}

func (f *Forwarder) remember(machineID string, key digest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := append(f.recent[machineID], key)
	if extra := len(kept) - rememberedBatches; extra > 0 {
		kept = slices.Clone(kept[extra:])
	}
	f.recent[machineID] = kept
}
