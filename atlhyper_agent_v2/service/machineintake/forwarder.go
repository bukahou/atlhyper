// Package machineintake 把不在 K8s 里的机器送来的数据交给同一个 Pod 里的采集器。
//
// 采集器为它单独开一个只听本机的接收口（配置见 atlhyper_station/collectorconfig 的 machines.go）；是哪台机器写在请求头里，
// 由采集器写进每条数据。内容原样转交，不解析。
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
	readyTimeout   = time.Second
	// forwardAtOnce 同时交几批
	forwardAtOnce = 4
	// rememberedBatches 每台机器记住最近交出去的几批。机器一次只送一批，重送的一定是最近的那一两批
	rememberedBatches = 32
)

var log = logger.Module("MachineIntake")

type digest = [sha256.Size]byte

// Forwarder 交给采集器，并认出重送的
type Forwarder struct {
	base   string
	client *http.Client

	mu     sync.Mutex
	recent map[string][]digest // 机器编号 → 最近收下的几批，新的在后
}

// NewForwarder address 是采集器收机器数据的口（主机:端口）
func NewForwarder(address string) *Forwarder {
	return &Forwarder{base: "http://" + address, client: &http.Client{Timeout: forwardTimeout}, recent: map[string][]digest{}}
}

// Ready 采集器的那个口开着没有。没装遥测、采集器是旧的、正在重启时没有：这时不去取，Master 就知道现在接不了
func (f *Forwarder) Ready(ctx context.Context) bool {
	dialer := net.Dialer{Timeout: readyTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", f.base[len("http://"):])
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.base+"/v1/"+b.Signal, bytes.NewReader(b.Body))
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
		f.remember(b.MachineID, key)
		return agentproto.OutcomeStored
	case retryable(resp.StatusCode):
		return agentproto.OutcomeLater
	}
	log.Warn("采集器不收机器的这一批", "machine", b.MachineName, "signal", b.Signal, "bytes", len(b.Body), "status", resp.StatusCode)
	return agentproto.OutcomeRefused
}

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
