// atlhyper_master_v2/service/operations/command.go
// CommandService 指令写入服务
// 负责接收 Web/AI 的指令请求，校验后写入 MQ 并持久化到数据库
package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("CommandService")

// CommandService 指令服务
type CommandService struct {
	bus      mq.Producer
	cmdRepo  database.CommandHistoryRepository
	presence ClusterPresence
	bootAt   time.Time // 本进程开始的时刻：内存队列此前的内容都已丢失
}

// ClusterPresence 判断集群是否有在线的 Agent
type ClusterPresence interface {
	IsClusterOnline(clusterID string) bool
}

// NewCommandService 创建 CommandService
func NewCommandService(bus mq.Producer, cmdRepo database.CommandHistoryRepository, presence ClusterPresence) *CommandService {
	return &CommandService{
		bus:      bus,
		cmdRepo:  cmdRepo,
		presence: presence,
		bootAt:   time.Now(),
	}
}

// CreateCommand 创建指令
func (s *CommandService) CreateCommand(ctx context.Context, req *model.CreateCommandRequest) (*model.CreateCommandResponse, error) {
	// 1. 校验
	if err := s.validateRequest(req); err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrInvalidCommand, err)
	}
	// 没有在线 Agent 的集群不建指令：发了也没人取，任意集群 ID 也不会在队列里留下东西
	if !s.presence.IsClusterOnline(req.ClusterID) {
		return nil, fmt.Errorf("%w: %s", model.ErrClusterOffline, req.ClusterID)
	}

	// 2. 指令 ID：调用方给了就用，否则生成
	commandID := req.CommandID
	if commandID == "" {
		commandID = uuid.New().String()
	}

	// 3. 构建 Command
	cmd := &command.Command{
		ID:        commandID,
		ClusterID: req.ClusterID,
		Action:    req.Action,
		Kind:      req.TargetKind,
		Namespace: req.TargetNamespace,
		Name:      req.TargetName,
		Params:    req.Params,
		Source:    req.Source,
		CreatedBy: issuer(req),
		CreatedAt: time.Now(),
		Expect:    req.Expect,
	}

	// 4. 先持久化指令历史（只写需要留痕的指令，见 command.RecordsHistory）。
	// 指令一入队 Agent 就可能立刻执行并回报结果，回报时要找得到这条历史；
	// 若先入队后写历史，结果先到就对不上，历史会永远停在 pending。
	var history *database.CommandHistory
	var historyErr error
	if command.RecordsHistory(req.Action, req.Source) {
		paramsJSON, _ := json.Marshal(req.Params)
		history = &database.CommandHistory{
			CommandID:       commandID,
			ClusterID:       req.ClusterID,
			Source:          historySource(req),
			UserID:          req.UserID,
			Issuer:          cmd.CreatedBy,
			Action:          req.Action,
			TargetKind:      req.TargetKind,
			TargetNamespace: req.TargetNamespace,
			TargetName:      req.TargetName,
			Params:          string(paramsJSON),
			Status:          command.StatusPending,
			CreatedAt:       cmd.CreatedAt,
		}
		// 写历史不随请求取消：指令可能照样入队，历史必须跟上
		historyErr = s.cmdRepo.Create(context.WithoutCancel(ctx), history)
		if historyErr != nil {
			// 会改集群的指令必须留痕：历史写不进就不下发。只读指令照常下发（只是这一条查不到历史）
			if command.IsWriteAction(req.Action) {
				log.Error("指令历史写不进，写指令不下发", "cmd", commandID, "action", req.Action, "err", historyErr)
				return nil, fmt.Errorf("%w: %w", model.ErrHistoryNotRecorded, historyErr)
			}
			log.Error("指令历史持久化失败", "err", historyErr)
		}
	}

	// 5. 写入 MQ（按来源路由 topic）
	topic := mq.TopicOps
	if req.Source == command.SourceAI {
		topic = mq.TopicAI
	}
	if err := s.bus.EnqueueCommand(req.ClusterID, topic, cmd); err != nil {
		if history != nil && historyErr == nil {
			s.markHistoryFailed(history, err)
		}
		return nil, fmt.Errorf("%w: %w", model.ErrEnqueueFailed, err)
	}

	return &model.CreateCommandResponse{
		CommandID: commandID,
		Status:    "pending",
	}, nil
}

// PurgeHistoryBefore 删除早于 before 的指令历史，返回删除的行数。还没结束的方案下发过的指令留着：主控重启后接手时按它核对
// 上一条指令，清掉了会被当成没发过、再下发一次；方案结束后照常清
func (s *CommandService) PurgeHistoryBefore(ctx context.Context, before time.Time) (int64, error) {
	return s.cmdRepo.DeleteBefore(ctx, before, model.PlanOpenStatuses)
}

// markHistoryFailed 指令没能入队时，把已写下的历史标成失败
func (s *CommandService) markHistoryFailed(history *database.CommandHistory, cause error) {
	now := time.Now()
	history.Status = command.StatusFailed
	history.ErrorMessage = "指令未能入队: " + cause.Error()
	history.FinishedAt = &now
	if _, err := s.cmdRepo.UpdateFrom(context.Background(), history, command.StatusPending); err != nil {
		log.Error("更新指令历史失败", "cmd", history.CommandID, "err", err)
	}
}

// markHistoryWithdrawn 指令到时限还没被 Agent 取走、已撤回：历史记为超时（没有执行）
func (s *CommandService) markHistoryWithdrawn(cmdID string) {
	ctx := context.Background()
	history, err := s.cmdRepo.GetByCommandID(ctx, cmdID)
	if err != nil || history == nil {
		return // 不留痕的指令没有历史
	}
	now := time.Now()
	history.Status = command.StatusTimeout
	history.ErrorMessage = "Agent 没在时限内取走，已撤回，没有执行"
	history.FinishedAt = &now
	if _, err := s.cmdRepo.UpdateFrom(ctx, history, command.StatusPending); err != nil {
		log.Error("更新指令历史失败", "cmd", cmdID, "err", err)
	}
}

// WithdrawCommand 指令历史里已记为撤回的指令：从队列里拿掉、唤醒等结果的一方（撤不撤得掉由历史那一行定，见 mq.Producer）
func (s *CommandService) WithdrawCommand(cmdID string) { s.bus.WithdrawCommand(cmdID) }

// validateRequest 校验请求
func (s *CommandService) validateRequest(req *model.CreateCommandRequest) error {
	if req.ClusterID == "" {
		return fmt.Errorf("cluster_id required")
	}
	if req.Action == "" {
		return fmt.Errorf("action required")
	}

	// 「来源 × 动作」必须在允许名单里（Agent 执行前按同一份名单再核对一次）
	if err := command.CheckSource(req.Action, req.Source); err != nil {
		return err
	}

	// 目标的命名空间 / 名字必须是合法的 K8s 资源名
	if err := command.ValidateTarget(req.TargetNamespace, req.TargetName); err != nil {
		return err
	}

	// 写动作只对名单里的对象类型做（Agent 执行前按同一份名单再核对一次）
	if err := command.CheckTargetKind(req.Action, req.TargetKind); err != nil {
		return err
	}

	// delete 只实现了删 Pod
	if req.Action == command.ActionDelete {
		if err := command.ValidateDeleteKind(req.TargetKind); err != nil {
			return err
		}
	}

	// 某些操作需要目标信息
	needsTarget := map[string]bool{
		command.ActionScale:        true,
		command.ActionRestart:      true,
		command.ActionDelete:       true,
		command.ActionCordon:       true,
		command.ActionUncordon:     true,
		command.ActionUpdateImage:  true,
		command.ActionSetResources: true,
		command.ActionGetLogs:      true,
	}
	if needsTarget[req.Action] {
		if req.TargetKind == "" || req.TargetName == "" {
			return fmt.Errorf("target_kind and target_name required for action: %s", req.Action)
		}
	}

	return nil
}

// ExecuteCommandSync 创建指令并同步等待 Agent 执行结果
func (s *CommandService) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error) {
	queuedAt := time.Now()
	resp, err := s.CreateCommand(ctx, req)
	if err != nil {
		return nil, err
	}
	res, err := s.WaitCommandResult(ctx, resp.CommandID, timeout)
	s.recordSpans(ctx, resp.CommandID, req.Action, req.Params, queuedAt, res, err)
	return res, err
}

// WaitCommandResult 等一条已入队指令的结果；到时限还没被取走的已撤回（ErrNotDelivered），历史记为超时
func (s *CommandService) WaitCommandResult(ctx context.Context, cmdID string, timeout time.Duration) (*command.Result, error) {
	result, err := s.bus.WaitCommandResult(ctx, cmdID, timeout)
	if err != nil {
		if errors.Is(err, mq.ErrNotDelivered) {
			s.markHistoryWithdrawn(cmdID)
		}
		return nil, fmt.Errorf("wait command %s: %w", cmdID, err)
	}
	if result == nil {
		// 总线约定 err 为 nil 时一定有结果；守住这个约定，调用方不必再判空
		return nil, fmt.Errorf("wait command %s: %w", cmdID, mq.ErrWaitTimeout)
	}
	return result, nil
}

// historySource 指令历史里记的来源：调用方另给了就用它（如 3 档自己执行的方案记 ai），否则同下发通道
func historySource(req *model.CreateCommandRequest) string {
	if req.HistorySource != "" {
		return req.HistorySource
	}
	return req.Source
}

// issuer 指令的下发者，随指令带给 Agent 写进执行记录、存进指令历史：调用方给的（AI 工具经底座给出，如 chat:conv:<对话>:user:<id>），
// 否则 "user:<id>" 或来源（ai / web）
func issuer(req *model.CreateCommandRequest) string {
	if req.Issuer != "" {
		return req.Issuer
	}
	if req.UserID > 0 {
		return fmt.Sprintf("user:%d", req.UserID)
	}
	return req.Source
}

// ResultUnknownAfter 本进程里建的指令，历史停在等待 / 执行中、内存队列也不再跟踪多久之后记结果未知（远长于写历史到入队之间）
const ResultUnknownAfter = time.Minute

// lostResultSweepEvery 扫一遍「结果没记下来」的间隔（启动时先扫一遍）
const lostResultSweepEvery = time.Minute

// lostResultPage 一次从历史里取多少条来判
const lostResultPage = 200

// lostResultMessage 记为结果未知时写进历史的说明
const lostResultMessage = "执行结果没记下来（主控重启过，或结果写不进指令历史）：指令可能已经执行"

// neverTakenMessage 还没被 Agent 取走就不在队列里了的写指令
const neverTakenMessage = "指令没被 Agent 取走就不在队列里了（主控重启过，或没能入队），没有执行"

// resultLost 历史里这条指令的结果是不是已经没法再等到：结果未知的规则只在这里。
// 历史停在等待 / 执行中，且内存队列不再跟踪它（没在排队、没在执行、也没有待写入的结果），
// 且它建于本进程开始之前（重启丢了队列）或建了超过 ResultUnknownAfter。
// 没被 Agent 取走而撤回 / 过期的，撤回与过期时已记超时（没执行），不在此列
func resultLost(row *database.CommandHistory, tracked bool, bootAt, now time.Time) bool {
	if tracked || (row.Status != command.StatusPending && row.Status != command.StatusRunning) {
		return false
	}
	return row.CreatedAt.Before(bootAt) || now.Sub(row.CreatedAt) >= ResultUnknownAfter
}

// settleLost 结果没法再等到的指令记成什么：会改集群的指令交给 Agent 之前必定先记执行中（见 agentsdk 的 claim），
// 还停在等待中的就是没被取走 → 超时（确定没执行）；其余 → 结果未知（可能已经执行）
func settleLost(row *database.CommandHistory, now time.Time) {
	if row.Status == command.StatusPending && command.IsWriteAction(row.Action) {
		row.Status, row.ErrorMessage, row.FinishedAt = command.StatusTimeout, neverTakenMessage, &now
		return
	}
	row.Status, row.ErrorMessage = command.StatusUnknown, lostResultMessage
}

// MarkLostResults 把结果已经没法再等到的指令在历史里记下结论（见 settleLost），返回记了几条
func (s *CommandService) MarkLostResults(ctx context.Context, now time.Time) (int, error) {
	// 只看建于本进程开始之前、或建了超过 ResultUnknownAfter 的；更新的那些要么还在队列里，要么还在写历史到入队之间
	until := now.Add(-ResultUnknownAfter)
	if s.bootAt.After(until) {
		until = s.bootAt
	}
	marked := 0
	for _, status := range []string{command.StatusPending, command.StatusRunning} {
		offset := 0 // 跳过的（还在跟踪的）条数；记过的已不再是这个状态，不占位置
		for {
			rows, err := s.cmdRepo.List(ctx, database.CommandQueryOpts{Status: status, Until: until, Limit: lostResultPage, Offset: offset})
			if err != nil {
				return marked, fmt.Errorf("读指令历史: %w", err)
			}
			for _, row := range rows {
				tracked, err := s.bus.GetCommandStatus(row.CommandID)
				if err != nil {
					return marked, fmt.Errorf("查内存队列: %w", err)
				}
				if !resultLost(row, tracked != nil, s.bootAt, now) {
					offset++
					continue
				}
				settleLost(row, now)
				ok, err := s.cmdRepo.UpdateFrom(ctx, row, status)
				if err != nil {
					return marked, fmt.Errorf("记结果未知 %s: %w", row.CommandID, err)
				}
				if ok { // 影响 0 行 = 取出列表之后回执刚到：以回执为准，已不再是这个状态，不占位置
					marked++
				}
			}
			if len(rows) < lostResultPage {
				break
			}
		}
	}
	return marked, nil
}

// RunLostResultSweep 启动时扫一遍，之后每 lostResultSweepEvery 扫一遍，随 ctx 结束
func (s *CommandService) RunLostResultSweep(ctx context.Context) {
	sweep := func() {
		n, err := s.MarkLostResults(ctx, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("把结果没记下来的指令记为结果未知失败，下一轮再试", "marked", n, "err", err)
		case n > 0:
			log.Warn("指令的执行结果没记下来，已记下结论（没被取走的写指令记超时，其余记结果未知）", "count", n)
		}
	}
	sweep()
	ticker := time.NewTicker(lostResultSweepEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}
