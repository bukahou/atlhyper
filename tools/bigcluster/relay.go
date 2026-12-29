package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"

	"AtlHyper/common"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/tools/bigcluster/kubeapi"
	"AtlHyper/tools/bigcluster/world"
)

// push 一轮：从 Agent 要第一个列表到快照推到、主控收下
type push struct {
	At         time.Time
	Listing    time.Duration // 第一个列表请求到 → 最后一个列表响应写完
	Collect    time.Duration // 第一个列表请求到 → 快照推到（列表、转换、编码、压缩）
	PlainBytes int
	WireBytes  int
	// AddedBytes 接上去的遥测（压缩前）
	AddedBytes int
	Accept     time.Duration // 主控收下用了多久（解压、解码、排上）
	Status     int
}

// relay 站在 Agent 与主控之间：量快照，按要求接上遥测；其余请求原样转
type relay struct {
	api       *kubeapi.Server
	master    *url.URL
	forward   *httputil.ReverseProxy
	telemetry func(now time.Time) *cluster.OTelSnapshot // nil = 不接
	stored    *world.Flavor                             // 环境里要查库的那几样照这一种环境补上（这里没有库，Agent 查不到）；nil = 不补

	mu     sync.Mutex
	pushes []push
}

func newRelay(api *kubeapi.Server, master *url.URL, telemetry func(time.Time) *cluster.OTelSnapshot) *relay {
	return &relay{api: api, master: master, forward: httputil.NewSingleHostReverseProxy(master), telemetry: telemetry}
}

func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != "/agent/snapshot" {
		r.forward.ServeHTTP(w, req)
		return
	}
	arrived := time.Now()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	first, last := r.api.TakeRound()
	p := push{At: arrived, Listing: last.Sub(first), Collect: arrived.Sub(first), WireBytes: len(body)}
	if r.telemetry != nil {
		body, err = r.addTelemetry(body, &p)
	} else {
		p.PlainBytes, err = plainSize(body)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	out, err := http.NewRequestWithContext(req.Context(), http.MethodPost, r.master.String()+req.URL.Path, bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	out.Header = req.Header.Clone()
	out.Header.Del("Content-Length")
	started := time.Now()
	resp, err := http.DefaultClient.Do(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	p.Accept, p.Status = time.Since(started), resp.StatusCode
	r.mu.Lock()
	r.pushes = append(r.pushes, p)
	r.mu.Unlock()
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// addTelemetry 快照是一个 JSON 对象：在末尾的 } 之前接上 telemetry 与 otel 两项（同名的以后面的为准），不用整份解开
func (r *relay) addTelemetry(body []byte, p *push) ([]byte, error) {
	plain, err := gunzip(body)
	if err != nil {
		return nil, err
	}
	p.PlainBytes = len(plain)
	if r.stored != nil {
		if plain, err = withStoredFacts(plain, r.stored); err != nil {
			return nil, err
		}
	}
	extra, err := json.Marshal(struct {
		Telemetry string                `json:"telemetry"`
		OTel      *cluster.OTelSnapshot `json:"otel"`
	}{cluster.TelemetryClickHouse, r.telemetry(p.At)})
	if err != nil {
		return nil, err
	}
	p.AddedBytes = len(extra)
	plain = append(plain[:bytes.LastIndexByte(plain, '}')], ',')
	return common.GzipBytes(append(plain, extra[1:]...))
}

func gunzip(body []byte) ([]byte, error) {
	zr, err := common.MaybeGunzipReaderAuto(io.NopCloser(bytes.NewReader(body)), "gzip")
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func plainSize(body []byte) (int, error) {
	zr, err := common.MaybeGunzipReaderAuto(io.NopCloser(bytes.NewReader(body)), "gzip")
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	n, err := io.Copy(io.Discard, zr)
	return int(n), err
}

// take 到现在为止的各轮；之后从头记
func (r *relay) take() []push {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.pushes
	r.pushes = nil
	return out
}

// withStoredFacts 补上环境里要查库的几样：最近没有收到日志，库里存了一天的数，开了指标的入口连得上、还没有请求
func withStoredFacts(plain []byte, flavor *world.Flavor) ([]byte, error) {
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(plain, &snapshot); err != nil {
		return nil, err
	}
	var env *cluster.Environment
	if err := json.Unmarshal(snapshot["environment"], &env); len(snapshot["environment"]) > 0 && err != nil {
		return nil, err
	}
	if env == nil {
		return plain, nil // Agent 还没认完第一次
	}
	env.Store = &cluster.StoreUsage{UsedBytes: 420 << 20, FreeBytes: 19 << 30, TotalBytes: 20 << 30, DayBytes: 310 << 20}
	if env.ContainerLogs != nil {
		env.ContainerLogs.Received = []cluster.LogSource{}
	}
	env.IngressScrapes = []cluster.IngressScrape{}
	if flavor.IngressMetrics {
		kind := cluster.IngressTraefik
		if flavor.Gateway {
			kind = cluster.IngressCilium
		}
		env.IngressScrapes = append(env.IngressScrapes, cluster.IngressScrape{Kind: kind, Reached: 1})
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	snapshot["environment"] = raw
	return json.Marshal(snapshot)
}
