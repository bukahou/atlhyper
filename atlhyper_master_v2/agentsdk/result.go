// atlhyper_master_v2/agentsdk/result.go
// 处理指令执行结果
package agentsdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"AtlHyper/model_v3/command"
)

// 使用 server.go 中定义的 log 变量

// maxResultBytes 一条执行结果的上限：读类指令的输出（日志、链路、大模型内容）各有条数与字数上限，正常远到不了；
// 防的是异常的 Agent 一次把 Master 的内存吃满
const maxResultBytes = 64 << 20

// handleResult 处理执行结果上报
// POST /agent/result
func (s *Server) handleResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Agent 上报的就是 command.Result（同一个结构，⛔ 不另定义一份：此前另一份漏了失败类别、执行时间的单位也对不上）
	var result command.Result
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxResultBytes)).Decode(&result); err != nil {
		log.ErrorContext(r.Context(), "解析执行结果失败", "err", err)
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if result.CommandID == "" {
		http.Error(w, "commandId is required", http.StatusBadRequest)
		return
	}
	// 不认识的类别（比 Master 新的 Agent）按「其他失败」，⛔ 不把不认识的值传给界面
	if result.Code != "" && !command.IsKnownResultCode(result.Code) {
		result.Code = command.CodeFailed
	}

	// 确认指令完成。回报方的集群交给队列核对：指令不属于它时不写入结果
	reporter := clusterFor(r, r.Header.Get("X-Cluster-ID"))
	accepted, err := s.bus.AckCommand(reporter, result.CommandID, &result)
	if err != nil {
		if errors.Is(err, command.ErrNotOwnedByCluster) {
			log.WarnContext(r.Context(), "拒绝回报不属于自己集群的指令结果", "cmd", result.CommandID, "reporter", reporter)
			http.Error(w, "command does not belong to this cluster", http.StatusForbidden)
			return
		}
		log.ErrorContext(r.Context(), "确认指令完成失败", "err", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	// 持久化执行结果到数据库；写不进时后台按指令号重试（Agent 不会重发，⛔ 不靠它补）。
	// 写的是队列采纳的那一条：第一次的写库失败、之后来了相反的回报时，历史与等待方拿到的是同一个结论。
	// 队列里没有这条指令（主控重启过、或过了保留期）时队列核对不了归属，按历史里的集群再核对一次
	if err := s.persistResult(context.WithoutCancel(r.Context()), reporter, result.CommandID, accepted); err != nil {
		if errors.Is(err, command.ErrNotOwnedByCluster) {
			log.WarnContext(r.Context(), "拒绝回报不属于自己集群的指令结果（按指令历史核对）", "cmd", result.CommandID, "reporter", reporter)
			http.Error(w, "command does not belong to this cluster", http.StatusForbidden)
			return
		}
		s.retryPersist(reporter, result.CommandID, accepted)
	}

	log.DebugContext(r.Context(), "已收到执行结果", "cmd", result.CommandID, "success", result.Success)

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(ResultResponse{Status: "ok"})
}

// defaultPersistRetryDelays 执行结果写不进历史时的重试间隔：合计约 1 分钟，远短于内存队列保留已完成状态的时长
// （memory.FinishedRetention），重试期间状态查询仍读得到结论。重试都失败时历史留在等待中，之后按结果未知处理
var defaultPersistRetryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

// retryPersist 后台重试写执行结果：按指令号幂等（已有最终结果的不再改），随 Stop 结束
func (s *Server) retryPersist(reporter, cmdID string, result *command.Result) {
	if s.life == nil {
		return // 没经 NewServer 建（只在测试里），没有可约束重试的生命周期
	}
	delays := s.persistRetryDelays
	if len(delays) == 0 {
		delays = defaultPersistRetryDelays
	}
	kept := result.Metadata() // 历史只存结论；重试期间不拿着输出
	s.persistRetries.Add(1)
	go func() {
		defer s.persistRetries.Done()
		for i, d := range delays {
			timer := time.NewTimer(d)
			select {
			case <-s.life.Done():
				timer.Stop()
				log.Warn("停机打断了执行结果的重试，历史留在等待中", "cmd", cmdID)
				return
			case <-timer.C:
			}
			err := s.persistResult(s.life, reporter, cmdID, &kept)
			if err == nil {
				log.Info("执行结果重试后已记入历史", "cmd", cmdID, "attempt", i+2)
				return
			}
			if errors.Is(err, command.ErrNotOwnedByCluster) {
				log.Warn("指令历史属于另一个集群，执行结果不记入", "cmd", cmdID, "reporter", reporter)
				return
			}
		}
		log.Error("执行结果重试到上限仍没记入历史，之后按结果未知处理", "cmd", cmdID, "attempts", len(delays)+1)
	}()
}

// persistResult 持久化指令执行结果。reporter 是回报方的集群：非空且历史里这条指令属于另一个集群时
// 返回 command.ErrNotOwnedByCluster，不写入（空串表示不核对）
func (s *Server) persistResult(ctx context.Context, reporter, cmdID string, result *command.Result) error {
	if s.cmdRepo == nil {
		return nil
	}

	// 获取现有记录
	history, err := s.cmdRepo.GetByCommandID(ctx, cmdID)
	if err != nil {
		log.ErrorContext(ctx, "读取指令历史失败，执行结果未记入历史", "cmd", cmdID, "err", err)
		return err
	}
	if history == nil {
		// 没有历史记录，无需更新：Web 发起的观测查询不写历史（见 command.RecordsHistory），写历史失败的指令也没有
		log.DebugContext(ctx, "指令没有历史记录，跳过", "cmd", cmdID)
		return nil
	}
	if reporter != "" && history.ClusterID != "" && history.ClusterID != reporter {
		return command.ErrNotOwnedByCluster
	}
	if !slices.Contains(awaitingResult, history.Status) {
		// 已有最终结果：同一条结果的重复回报或重试，不改已存的（结果未知不算最终，迟到的结果照常补上）
		log.DebugContext(ctx, "指令历史已有最终结果，跳过", "cmd", cmdID, "status", history.Status)
		return nil
	}

	// 更新结果
	now := time.Now()
	history.FinishedAt = &now
	if result.Success {
		history.Status = command.StatusSuccess
	} else {
		history.Status = command.StatusFailed
	}
	history.ErrorMessage = result.Error

	// 只存执行结论：Output 只交给同步等待方，不进入持久化
	resultJSON, _ := json.Marshal(result.Metadata())
	history.Result = string(resultJSON)

	if history.StartedAt == nil {
		history.StartedAt = &now
	}
	history.DurationMs = now.Sub(history.CreatedAt).Milliseconds()

	if _, err := s.cmdRepo.UpdateFrom(ctx, history, awaitingResult...); err != nil {
		log.ErrorContext(ctx, "更新指令历史失败", "cmd", cmdID, "err", err)
		return err
	}
	return nil
}

// awaitingResult 历史里还能被执行结果写入的状态；其余是最终结果，不再改写
var awaitingResult = []string{command.StatusPending, command.StatusRunning, command.StatusUnknown}

// persistExpired 把未被执行的过期指令在历史里标成 timeout
func (s *Server) persistExpired(cmdID, reason string) {
	if s.cmdRepo == nil {
		return
	}
	ctx := context.Background()
	history, err := s.cmdRepo.GetByCommandID(ctx, cmdID)
	if err != nil || history == nil {
		return // 没有历史记录的指令（读查询）无需更新
	}
	now := time.Now()
	history.Status = command.StatusTimeout
	history.ErrorMessage = reason
	history.FinishedAt = &now
	history.DurationMs = now.Sub(history.CreatedAt).Milliseconds()
	if _, err := s.cmdRepo.UpdateFrom(ctx, history, command.StatusPending); err != nil {
		log.Error("更新指令历史失败", "cmd", cmdID, "err", err)
	}
}
