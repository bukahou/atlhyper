package gateway

import (
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/agentproto"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"AtlHyper/common"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// masterGateway Master 通信实现
//
// 使用 HTTP 协议与 Master 通信:
//   - 快照推送使用 Gzip 压缩 (减少带宽)
//   - 指令拉取使用长轮询 (减少请求频率)
//   - 所有请求带 X-Cluster-ID 头标识集群
//   - 配置了集群令牌时，所有请求带 Authorization: Bearer 头证明集群身份
type masterGateway struct {
	masterURL   string       // Master 服务地址
	clusterID   string       // 集群标识
	masterToken string       // 集群令牌（配置加载时已保证非空）；空 = 不带认证头。⛔ 不得写入日志或错误信息
	httpClient  *http.Client // HTTP 客户端 (复用连接)
}

// maxErrorBodyBytes 写进错误信息的响应体上限：只取开头一小段说明原因，不把整段内容带进日志
const maxErrorBodyBytes = 256

// NewMasterGateway 创建 Master 网关
//
// 参数:
//   - masterURL: Master 的 Agent 入口地址，如 "http://master:8081"
//   - clusterID: 集群标识
//   - masterToken: 集群令牌（Master 签发）；空串表示不带认证头
//   - httpTimeout: HTTP 客户端超时时间 (长轮询需要较长超时)
//
// 返回的网关带协议版本被拒后的统一暂停（见 protocolHoldGateway）
func NewMasterGateway(masterURL, clusterID, masterToken string, httpTimeout time.Duration) MasterGateway {
	return withProtocolHold(&masterGateway{
		masterURL:   masterURL,
		clusterID:   clusterID,
		masterToken: masterToken,
		httpClient: &http.Client{
			Timeout:   httpTimeout,
			Transport: keepAliveTransport(),
		},
	}, time.Now)
}

// idleMasterConns 留着复用的空闲连接数：几条长轮询、快照、心跳与同时回报的几条结果都发往同一个地址，
// 默认只留 2 条，多出来的每次都要重新建连接
const idleMasterConns = 12

func keepAliveTransport() http.RoundTripper {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	t = t.Clone()
	t.MaxIdleConnsPerHost = idleMasterConns
	return t
}

// newRequest 构建发往 Master 的请求：四条通道共用，保证集群标识与认证头一处设置、不会漏掉
func (g *masterGateway) newRequest(ctx context.Context, method, path string, query url.Values, body io.Reader) (*http.Request, error) {
	target := g.masterURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("X-Cluster-ID", g.clusterID)
	req.Header.Set(agentproto.Header, agentproto.HeaderValue())
	if g.masterToken != "" {
		req.Header.Set("Authorization", "Bearer "+g.masterToken)
	}
	return req, nil
}

// unexpectedStatusError 把非预期的状态码转成错误。
// 401 / 403 包成 ErrMasterRejectedIdentity，426 包成 *ProtocolRejectedError（ErrMasterRejectedProtocol），
// 让上层与日志能认出这是身份或协议版本问题，而不是网络问题。
func unexpectedStatusError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	reason := strings.TrimSpace(string(body))
	if resp.StatusCode == http.StatusUpgradeRequired {
		rejected := &ProtocolRejectedError{Detail: reason}
		if json.Unmarshal(body, &rejected.Rejection) != nil {
			rejected.Rejection = agentproto.Rejection{}
		}
		return rejected
	}
	status := &StatusError{Code: resp.StatusCode, Detail: reason}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w: %w", ErrMasterRejectedIdentity, status)
	}
	return status
}

// PushSnapshot 推送快照
func (g *masterGateway) PushSnapshot(ctx context.Context, snapshot *cluster.ClusterSnapshot) error {
	// 1. JSON 序列化
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("failed to marshal snapshot: %w", err)
	}

	// 2. Gzip 压缩 (快照数据较大，压缩可显著减少带宽)
	compressed, err := common.GzipBytes(data)
	if err != nil {
		return fmt.Errorf("failed to compress snapshot: %w", err)
	}

	// 3. 构建请求
	req, err := g.newRequest(ctx, http.MethodPost, "/agent/snapshot", nil, bytes.NewReader(compressed))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")

	// 4. 发送请求
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return unexpectedStatusError(resp)
	}

	return nil
}

// PollCommands 拉取指令 (长轮询)
func (g *masterGateway) PollCommands(ctx context.Context, topic string) ([]command.Command, error) {
	return g.pollList(ctx, url.Values{"topic": {topic}})
}

// PollWrites 见接口
func (g *masterGateway) PollWrites(ctx context.Context, topic string) ([]command.Command, error) {
	return g.pollList(ctx, url.Values{"topic": {topic}, agentproto.ParamReads: {agentproto.ReadsSeparate}})
}

func (g *masterGateway) pollList(ctx context.Context, query url.Values) ([]command.Command, error) {
	resp, err := g.poll(ctx, query)
	if err != nil || !resp.HasCommand || resp.Command == nil {
		return nil, err
	}
	return []command.Command{*resp.Command}, nil
}

// PollReads 见接口
func (g *masterGateway) PollReads(ctx context.Context, topic string) (*agentproto.CommandResponse, error) {
	resp, err := g.poll(ctx, url.Values{"topic": {agentproto.ReadsTopic(topic)}})
	return resp, readsUnsupported(err)
}

// CheckReads 见接口
func (g *masterGateway) CheckReads(ctx context.Context, topic string) (int, error) {
	resp, err := g.poll(ctx, url.Values{"topic": {agentproto.ReadsTopic(topic)}, agentproto.ParamCheck: {"1"}})
	if err == nil && ctx.Err() != nil {
		err = ctx.Err() // 没等到答复（poll 不把超时当错误）：支不支持还不知道
	}
	if err != nil {
		return 0, readsUnsupported(err)
	}
	return resp.MaxParallel, nil
}

// readsUnsupported 旧版 Master 对不认识的话题回 400
func readsUnsupported(err error) error {
	var status *StatusError
	if errors.As(err, &status) && status.Code == http.StatusBadRequest {
		return fmt.Errorf("%w: %w", ErrReadsUnsupported, err)
	}
	return err
}

// poll 取一次指令。没有指令、等的期间超时或取消时返回空的响应
func (g *masterGateway) poll(ctx context.Context, query url.Values) (*agentproto.CommandResponse, error) {
	// 集群 ID 与 topic 经 url.Values 转义：取值里的 & # 空格等字符不会改变请求的含义
	query.Set("cluster_id", g.clusterID)
	req, err := g.newRequest(ctx, http.MethodGet, "/agent/commands", query, nil)
	if err != nil {
		return nil, err
	}

	resp, err := g.httpClient.Do(req)
	if err != nil {
		// 超时或取消是正常的长轮询行为，不返回错误
		if ctx.Err() != nil {
			return &agentproto.CommandResponse{}, nil
		}
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	// 204 表示没有指令
	if resp.StatusCode == http.StatusNoContent {
		return &agentproto.CommandResponse{}, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, unexpectedStatusError(resp)
	}

	var out agentproto.CommandResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &out, nil
}

// ReportResult 上报执行结果
func (g *masterGateway) ReportResult(ctx context.Context, result *command.Result) error {
	data, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("failed to marshal result: %w", err)
	}

	req, err := g.newRequest(ctx, http.MethodPost, "/agent/result", nil, bytes.NewReader(data))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return unexpectedStatusError(resp)
	}

	return nil
}

// maxProbeTargetsBody 探测配置响应的上限（几百个域名也远小于它）
const maxProbeTargetsBody = 1 << 20

// GetProbeTargets 拉外部探测的配置
func (g *masterGateway) GetProbeTargets(ctx context.Context) ([]probe.Target, error) {
	req, err := g.newRequest(ctx, http.MethodGet, "/agent/probe-targets", nil, nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, unexpectedStatusError(resp)
	}
	var body probe.TargetsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxProbeTargetsBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("failed to decode probe targets: %w", err)
	}
	return body.Targets, nil
}

// Heartbeat 心跳
func (g *masterGateway) Heartbeat(ctx context.Context) error {
	body, err := json.Marshal(agent.HeartbeatRequest{Version: buildinfo.Version()})
	if err != nil {
		return fmt.Errorf("编码心跳: %w", err)
	}
	req, err := g.newRequest(ctx, http.MethodPost, "/agent/heartbeat", nil, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return unexpectedStatusError(resp)
	}

	return nil
}
