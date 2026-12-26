package gateway

import (
	"context"
	"errors"
	"sync"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

var log = logger.Module("Gateway")

// Master 因协议版本拒收后的退避：第一次停 30 秒，之后每次被拒翻倍，最长 10 分钟
const (
	protocolHoldFirst = 30 * time.Second
	protocolHoldMax   = 10 * time.Minute
)

// ErrProtocolHold 正在因协议版本被拒而暂停发送，这一次没有发（到点自动再试）
var ErrProtocolHold = errors.New("Master 拒绝了本 Station 的协议版本，暂停发送中")

// IsProtocolRejection 这个错误是协议版本被拒、或正在因此暂停：暂停机制已统一记过日志，调用方不必再记
func IsProtocolRejection(err error) bool {
	return errors.Is(err, ErrProtocolHold) || errors.Is(err, ErrMasterRejectedProtocol)
}

// protocolHoldGateway 给 MasterGateway 加上「协议版本被拒后各通道一起暂停、到点再试一次」：
// 版本不合重试不会自己好（要升级一侧），五条通道照常发只会让两边每隔几秒记一条。
// 被拒、仍被拒、恢复各记一条日志，暂停期间不记
type protocolHoldGateway struct {
	inner MasterGateway
	hold  protocolHold
}

func withProtocolHold(inner MasterGateway, now func() time.Time) *protocolHoldGateway {
	return &protocolHoldGateway{inner: inner, hold: protocolHold{now: now}}
}

func (g *protocolHoldGateway) call(send func() error) error {
	if err := g.hold.ready(); err != nil {
		return err
	}
	err := send()
	logProtocolHold(g.hold.observe(err), err)
	return err
}

func (g *protocolHoldGateway) PushSnapshot(ctx context.Context, snapshot *cluster.ClusterSnapshot) error {
	return g.call(func() error { return g.inner.PushSnapshot(ctx, snapshot) })
}

func (g *protocolHoldGateway) PollCommands(ctx context.Context, topic string) (commands []command.Command, err error) {
	err = g.call(func() error {
		commands, err = g.inner.PollCommands(ctx, topic)
		return err
	})
	return commands, err
}

func (g *protocolHoldGateway) PollWrites(ctx context.Context, topic string) (commands []command.Command, err error) {
	err = g.call(func() error {
		commands, err = g.inner.PollWrites(ctx, topic)
		return err
	})
	return commands, err
}

func (g *protocolHoldGateway) PollReads(ctx context.Context, topic string) (resp *agentproto.CommandResponse, err error) {
	err = g.call(func() error {
		resp, err = g.inner.PollReads(ctx, topic)
		return err
	})
	return resp, err
}

func (g *protocolHoldGateway) CheckReads(ctx context.Context, topic string) (maxParallel int, err error) {
	err = g.call(func() error {
		maxParallel, err = g.inner.CheckReads(ctx, topic)
		return err
	})
	return maxParallel, err
}

func (g *protocolHoldGateway) ReportResult(ctx context.Context, result *command.Result) error {
	return g.call(func() error { return g.inner.ReportResult(ctx, result) })
}

func (g *protocolHoldGateway) Heartbeat(ctx context.Context) error {
	return g.call(func() error { return g.inner.Heartbeat(ctx) })
}

func (g *protocolHoldGateway) GetProbeTargets(ctx context.Context) (targets []probe.Target, err error) {
	err = g.call(func() error {
		targets, err = g.inner.GetProbeTargets(ctx)
		return err
	})
	return targets, err
}

// protocolHold 暂停状态。零值可用（时钟为 time.Now）
type protocolHold struct {
	mu      sync.Mutex
	now     func() time.Time
	until   time.Time     // 这之前不发
	next    time.Duration // 下一次被拒后停多久；0 = protocolHoldFirst
	rejects int           // 连续被拒的次数（到点重试又被拒才加一）
}

// holdEvent 一次发送结果让暂停状态发生的变化
type holdEvent int

const (
	holdNone     holdEvent = iota // 没有变化，不记
	holdStarted                   // 第一次被拒，开始暂停
	holdExtended                  // 到点重试仍被拒，暂停加长
	holdLifted                    // 被拒之后第一次发成功，恢复
)

// holdChange 一次发送结果带来的变化：事件、（被拒时）这次停多久、连续被拒的次数
type holdChange struct {
	event   holdEvent
	delay   time.Duration
	rejects int
}

func (h *protocolHold) clock() time.Time {
	if h.now == nil {
		return time.Now()
	}
	return h.now()
}

// ready 现在能不能发：暂停中返回 ErrProtocolHold
func (h *protocolHold) ready() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clock().Before(h.until) {
		return ErrProtocolHold
	}
	return nil
}

// observe 记下一次发送的结果。
// 几条通道同时被拒时只有第一条算数：其余的落在已开始的暂停里，不再加长、不再记
func (h *protocolHold) observe(err error) holdChange {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.clock()
	if errors.Is(err, ErrMasterRejectedProtocol) {
		if now.Before(h.until) {
			return holdChange{}
		}
		delay := h.next
		if delay <= 0 {
			delay = protocolHoldFirst
		}
		h.until = now.Add(delay)
		h.next = min(delay*2, protocolHoldMax)
		h.rejects++
		if h.rejects == 1 {
			return holdChange{holdStarted, delay, h.rejects}
		}
		return holdChange{holdExtended, delay, h.rejects}
	}
	if err == nil && h.rejects > 0 {
		h.until, h.next, h.rejects = time.Time{}, 0, 0
		return holdChange{event: holdLifted}
	}
	return holdChange{}
}

// logProtocolHold 被拒、仍被拒、恢复各记一条；错误码与双方版本取自 Master 的回复
func logProtocolHold(change holdChange, err error) {
	if change.event == holdNone {
		return
	}
	attrs := []any{"retryIn", change.delay}
	var rejected *ProtocolRejectedError
	if errors.As(err, &rejected) {
		attrs = append(attrs, "code", rejected.Rejection.Code, "agentVersion", rejected.Rejection.AgentVersion,
			"minVersion", rejected.Rejection.MinVersion, "masterVersion", rejected.Rejection.MasterVersion)
		if rejected.Rejection.Code == "" {
			attrs = append(attrs, "detail", rejected.Detail)
		}
	}
	switch change.event {
	case holdStarted:
		log.Error("Master 拒绝了本 Station 的协议版本，暂停发送、到点重试（code 为 agent_protocol_too_new 时要先升级 Master，其余要升级 Station）", attrs...)
	case holdExtended:
		log.Warn("Master 仍拒绝本 Station 的协议版本，继续暂停", append(attrs, "consecutiveRejects", change.rejects)...)
	case holdLifted:
		log.Info("Master 已接受本 Station 的协议版本，恢复发送")
	}
}
