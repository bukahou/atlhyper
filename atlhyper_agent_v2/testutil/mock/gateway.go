package mock

import (
	"context"
	"sync"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// MasterGateway mock
type MasterGateway struct {
	mu sync.Mutex

	PushSnapshotFn func(ctx context.Context, snapshot *cluster.ClusterSnapshot) error
	PollCommandsFn func(ctx context.Context, topic string) ([]command.Command, error)
	// PollReadsFn / CheckReadsFn 只取只读指令；nil = 对面是旧版 Master，只读指令照旧和别的一起从 PollCommandsFn 取
	PollReadsFn    func(ctx context.Context, topic string) (*agentproto.CommandResponse, error)
	CheckReadsFn   func(ctx context.Context, topic string) (int, error)
	PollWritesFn   func(ctx context.Context, topic string) ([]command.Command, error)
	ReportResultFn func(ctx context.Context, result *command.Result) error
	HeartbeatFn    func(ctx context.Context) error

	GetProbeTargetsFn func(ctx context.Context) ([]probe.Target, error)

	// Tracking fields for assertions
	PushSnapshotCalls int
	ReportResultCalls int
	LastSnapshot      *cluster.ClusterSnapshot
	LastResult        *command.Result
}

func (m *MasterGateway) PushSnapshot(ctx context.Context, snapshot *cluster.ClusterSnapshot) error {
	m.mu.Lock()
	m.PushSnapshotCalls++
	m.LastSnapshot = snapshot
	m.mu.Unlock()
	if m.PushSnapshotFn != nil {
		return m.PushSnapshotFn(ctx, snapshot)
	}
	return nil
}

func (m *MasterGateway) PollCommands(ctx context.Context, topic string) ([]command.Command, error) {
	if m.PollCommandsFn != nil {
		return m.PollCommandsFn(ctx, topic)
	}
	return nil, nil
}

func (m *MasterGateway) PollWrites(ctx context.Context, topic string) ([]command.Command, error) {
	if m.PollWritesFn != nil {
		return m.PollWritesFn(ctx, topic)
	}
	return m.PollCommands(ctx, topic)
}

func (m *MasterGateway) PollReads(ctx context.Context, topic string) (*agentproto.CommandResponse, error) {
	if m.PollReadsFn != nil {
		return m.PollReadsFn(ctx, topic)
	}
	return nil, gateway.ErrReadsUnsupported
}

func (m *MasterGateway) CheckReads(ctx context.Context, topic string) (int, error) {
	if m.CheckReadsFn != nil {
		return m.CheckReadsFn(ctx, topic)
	}
	return 0, gateway.ErrReadsUnsupported
}

func (m *MasterGateway) ReportResult(ctx context.Context, result *command.Result) error {
	m.mu.Lock()
	m.ReportResultCalls++
	m.LastResult = result
	m.mu.Unlock()
	if m.ReportResultFn != nil {
		return m.ReportResultFn(ctx, result)
	}
	return nil
}

func (m *MasterGateway) Heartbeat(ctx context.Context) error {
	if m.HeartbeatFn != nil {
		return m.HeartbeatFn(ctx)
	}
	return nil
}

func (m *MasterGateway) GetProbeTargets(ctx context.Context) ([]probe.Target, error) {
	if m.GetProbeTargetsFn != nil {
		return m.GetProbeTargetsFn(ctx)
	}
	return nil, nil
}
