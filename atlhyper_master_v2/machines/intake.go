package machines

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

// IngestPrefix 机器送数据与要配置的地址都在它下面；机器上的采集器自己在后面接 /v1/metrics（OTLP/HTTP 的标准路径）。
// 机器上的应用送来的在 IngestAppsPrefix 下面，也是标准的三个路径：混在一起就分不出哪些是机器自己的
const (
	IngestPrefix     = machine.IngestPath
	IngestAppsPrefix = machine.IngestAppsPath
)

// Upload 机器的一次上传
type Upload struct {
	Signal          string // agentproto.Signal*
	ContentType     string
	ContentEncoding string
	Size            int64 // 请求头里写的大小；-1 = 没写
	Body            io.Reader
}

// UploadResult 一次上传怎样了
type UploadResult int

const (
	// UploadStored Station 说存下了
	UploadStored UploadResult = iota
	// UploadRefused Station 的采集器明说不收，再送也一样
	UploadRefused
	// UploadTooLarge 一批太大
	UploadTooLarge
	// UploadUnsupported 不是 OTLP 的两种写法，或压缩办法认不出
	UploadUnsupported
	// UploadNoStation 这个集群的 Station 没有来取
	UploadNoStation
	// UploadLater 现在收不了：等着的太多，或等不到 Station 的回音
	UploadLater
)

// maxUploadsAtOnce 同时在收、在等的最多几个：每台机器一次只送一批
const maxUploadsAtOnce = 1000

// intake 收一批、转交、等回音
type intake struct {
	registry *registry
	relay    *relay
	active   atomic.Int64
	lastID   atomic.Uint64
	bootID   string // 编号的开头，换一次进程换一个：上一次主控取走的回执不会错认到这一次的
}

// receive 收下 m 送来的一批。先占位再读请求体：占不下的不读
func (in *intake) receive(ctx context.Context, m Machine, up Upload) UploadResult {
	if !supported(up) {
		return UploadUnsupported
	}
	largest := batchLimit(up.Signal)
	if up.Size > largest {
		return UploadTooLarge
	}
	if in.active.Add(1) > maxUploadsAtOnce {
		in.active.Add(-1)
		return UploadLater
	}
	defer in.active.Add(-1)

	size := up.Size
	if size < 0 {
		size = largest // 没写多大：先按最大的占着，读完就知道了
	}
	release, err := in.relay.reserve(m.ClusterID, m.ID, up.Signal, size)
	if errors.Is(err, errNoStation) {
		return UploadNoStation
	} else if err != nil {
		return UploadLater
	}
	defer release()
	body, err := io.ReadAll(io.LimitReader(up.Body, size+1))
	switch {
	case err != nil:
		return UploadLater // 传到一半断了
	case int64(len(body)) > size:
		return UploadTooLarge
	}
	outcome := in.relay.send(ctx, m.ClusterID, agentproto.MachineBatch{
		ID: in.nextID(), MachineID: m.ID, MachineName: m.Name,
		Signal: up.Signal, ContentType: up.ContentType, ContentEncoding: up.ContentEncoding, Body: body,
	})
	switch outcome {
	case agentproto.OutcomeStored:
		in.registry.seen(m.ID)
		if up.Signal == agentproto.SignalMetrics {
			in.registry.seenMetrics(m.ID)
		}
		return UploadStored
	case agentproto.OutcomeRefused:
		log.Warn("机器送来的一批 Station 的采集器不收，已让它丢掉", "cluster", m.ClusterID, "machine", m.Name, "signal", up.Signal, "bytes", len(body))
		return UploadRefused
	}
	return UploadLater
}

func (in *intake) nextID() string {
	return in.bootID + "-" + strconv.FormatUint(in.lastID.Add(1), 10)
}

func supported(up Upload) bool {
	switch up.ContentType {
	case "application/x-protobuf", "application/json":
	default:
		return false
	}
	switch up.ContentEncoding {
	case "", "gzip":
		return true
	}
	return false
}

// takeBatches Station 来取，最多等 wait
func (in *intake) takeBatches(ctx context.Context, clusterID string, wait time.Duration) []agentproto.MachineBatch {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return in.relay.take(ctx, clusterID)
}

// StatusCode 各种结果回什么状态码。机器上的官方采集器只在 429、502、503、504 时留着重送，别的 4xx、5xx 都当场丢掉
// （采集器 v0.151.0 的 exporter/otlphttpexporter/otlp.go），所以只有再送也没用的才回 4xx，⛔ 不回 500
func (r UploadResult) StatusCode() int {
	switch r {
	case UploadStored:
		return http.StatusOK
	case UploadRefused:
		return http.StatusBadRequest
	case UploadTooLarge:
		return http.StatusRequestEntityTooLarge
	case UploadUnsupported:
		return http.StatusUnsupportedMediaType
	}
	return http.StatusServiceUnavailable
}
