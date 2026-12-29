package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"AtlHyper/model_v3/agentproto"
)

// ErrMachinesUnsupported Master 是旧版，没有「不在 K8s 里的机器」这一样
var ErrMachinesUnsupported = errors.New("Master 不收不在 K8s 里的机器送来的数据")

// MachineBatchGateway 不在 K8s 里的机器送到 Master 的数据：来取，与回一声各批怎样了
type MachineBatchGateway interface {
	// TakeMachineBatches 取这个集群的，没有时 Master 挂着等；等到时限的返回空的。旧版 Master 返回 ErrMachinesUnsupported
	//
	// HTTP: GET /agent/ingest
	TakeMachineBatches(ctx context.Context) ([]agentproto.MachineBatch, error)
	// SettleMachineBatches 取走的几批各自怎样了
	//
	// HTTP: POST /agent/ingest/ack
	SettleMachineBatches(ctx context.Context, receipts []agentproto.MachineReceipt) error
}

// MasterClient 与 Master 通信的全部
type MasterClient interface {
	MasterGateway
	MachineBatchGateway
}

func (g *masterGateway) TakeMachineBatches(ctx context.Context) ([]agentproto.MachineBatch, error) {
	req, err := g.newRequest(ctx, http.MethodGet, agentproto.PathMachineBatches, nil, nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil // 等到时限、或正在停：长轮询平常就是这样
		}
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrMachinesUnsupported
	default:
		return nil, unexpectedStatusError(resp)
	}
	var out agentproto.MachineBatches
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed to decode machine batches: %w", err)
	}
	return out.Batches, nil
}

func (g *masterGateway) SettleMachineBatches(ctx context.Context, receipts []agentproto.MachineReceipt) error {
	body, err := json.Marshal(agentproto.MachineReceipts{Receipts: receipts})
	if err != nil {
		return err
	}
	req, err := g.newRequest(ctx, http.MethodPost, agentproto.PathMachineReceipts, nil, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return unexpectedStatusError(resp)
	}
	return nil
}

func (g *protocolHoldGateway) TakeMachineBatches(ctx context.Context) (batches []agentproto.MachineBatch, err error) {
	err = g.call(func() error {
		batches, err = g.inner.TakeMachineBatches(ctx)
		return err
	})
	return batches, err
}

func (g *protocolHoldGateway) SettleMachineBatches(ctx context.Context, receipts []agentproto.MachineReceipt) error {
	return g.call(func() error { return g.inner.SettleMachineBatches(ctx, receipts) })
}
