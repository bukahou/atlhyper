// atlhyper_master_v2/agentsdk/result.go
// 处理指令执行结果
package agentsdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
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

	// 会改集群的指令：先存进历史，存下了才唤醒等结果的一方、才回 200——没存下就说收到了，主控一重启这条结果就没了。
	// 只读的：等着看的人要的是内容，先交给他，再存结论。
	// 回报方的集群由队列与历史各核对一次：指令不属于它时不写入结果
	reporter := clusterFor(r, r.Header.Get("X-Cluster-ID"))
	action, tracked := s.bus.Tracked(result.CommandID)
	write := command.IsWriteAction(action)
	accepted := s.unstored.firstOf(&result) // 之前回报过、还没存下的那一条为准：历史与等待方拿到的是同一个结论
	ack := func() error {
		kept, err := s.bus.AckCommand(reporter, result.CommandID, accepted)
		if err == nil {
			accepted = kept
		}
		return err
	}
	if !write {
		if err := ack(); err != nil {
			s.replyResultError(w, r, reporter, result.CommandID, err)
			return
		}
	}
	recorded, err := s.persistResult(context.WithoutCancel(r.Context()), reporter, result.CommandID, accepted)
	if err != nil {
		if !errors.Is(err, command.ErrNotOwnedByCluster) {
			s.retryPersist(reporter, accepted, write)
		}
		s.replyResultError(w, r, reporter, result.CommandID, err)
		return
	}
	if write {
		if err := ack(); err != nil {
			s.replyResultError(w, r, reporter, result.CommandID, err)
			return
		}
	}
	if !recorded && !tracked {
		// 队列里没有、历史里也没有（过了保留期已清）：没有地方可记，再报也一样
		log.InfoContext(r.Context(), "回报的指令已经没有记录，拒绝", "cmd", result.CommandID, "reporter", reporter)
		http.Error(w, "command is no longer known", http.StatusGone)
		return
	}

	log.DebugContext(r.Context(), "已收到执行结果", "cmd", result.CommandID, "success", result.Success)

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(ResultResponse{Status: "ok"})
}

// replyResultError 结果没收下时回什么：不属于回报方的集群 403（再报也一样）；没存下 503（Agent 留着，过一会儿再报；
// 旧版 Agent 当场重试几次就放下，由后台的重试接着存）
func (s *Server) replyResultError(w http.ResponseWriter, r *http.Request, reporter, cmdID string, err error) {
	if errors.Is(err, command.ErrNotOwnedByCluster) {
		log.WarnContext(r.Context(), "拒绝回报不属于自己集群的指令结果", "cmd", cmdID, "reporter", reporter)
		http.Error(w, "command does not belong to this cluster", http.StatusForbidden)
		return
	}
	log.ErrorContext(r.Context(), "执行结果没存下，没有回收到", "cmd", cmdID, "err", err)
	http.Error(w, "result not stored, report it again later", http.StatusServiceUnavailable)
}

// defaultPersistRetryDelays 执行结果写不进历史时后台重试的间隔：合计约 1 分钟，远短于内存队列保留已完成状态的时长
// （memory.FinishedRetention）。新版 Agent 自己会再报；旧版 Agent 不留着，靠这里补。都失败时历史留在执行中，之后按结果未知处理
var defaultPersistRetryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

// unstoredResults 回报过、还没存进历史的结论（指令号 → 第一次回报的那一条），后台重试期间留着。零值可用
type unstoredResults struct {
	mu   sync.Mutex
	byID map[string]*command.Result
}

// firstOf 这条指令之前回报过、还没存下的那一条；没有时就是这一条
func (u *unstoredResults) firstOf(result *command.Result) *command.Result {
	u.mu.Lock()
	defer u.mu.Unlock()
	if first, ok := u.byID[result.CommandID]; ok {
		return first
	}
	return result
}

// hold 留下这一条；已经留着一条（后台正在重试）时为 false
func (u *unstoredResults) hold(result *command.Result) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, ok := u.byID[result.CommandID]; ok {
		return false
	}
	if u.byID == nil {
		u.byID = map[string]*command.Result{}
	}
	u.byID[result.CommandID] = result
	return true
}

func (u *unstoredResults) release(cmdID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.byID, cmdID)
}

// retryPersist 后台重试写执行结果，一条指令只有一轮：按指令号幂等（已有最终结果的不再改），随 Stop 结束。
// wake：存下之后唤醒等结果的一方（会改集群的指令，存下之前没有唤醒）
func (s *Server) retryPersist(reporter string, result *command.Result, wake bool) {
	if s.life == nil {
		return // 没经 NewServer 建（只在测试里），没有可约束重试的生命周期
	}
	delays := s.persistRetryDelays
	if len(delays) == 0 {
		delays = defaultPersistRetryDelays
	}
	meta := result.Metadata() // 历史只存结论；重试期间不拿着输出
	kept, cmdID := &meta, result.CommandID
	if !s.unstored.hold(kept) {
		return
	}
	s.persistRetries.Add(1)
	go func() {
		defer s.persistRetries.Done()
		defer s.unstored.release(cmdID)
		for i, d := range delays {
			timer := time.NewTimer(d)
			select {
			case <-s.life.Done():
				timer.Stop()
				log.Warn("停机打断了执行结果的重试，历史留在执行中", "cmd", cmdID)
				return
			case <-timer.C:
			}
			_, err := s.persistResult(s.life, reporter, cmdID, kept)
			if err == nil {
				log.Info("执行结果重试后已记入历史", "cmd", cmdID, "attempt", i+2)
				if wake {
					if _, err := s.bus.AckCommand(reporter, cmdID, kept); err != nil {
						log.Error("执行结果已记入历史，没能交给等结果的一方", "cmd", cmdID, "err", err)
					}
				}
				return
			}
			if errors.Is(err, command.ErrNotOwnedByCluster) {
				log.Warn("指令历史属于另一个集群，执行结果不记入", "cmd", cmdID, "reporter", reporter)
				return
			}
		}
		log.Error("执行结果重试到上限仍没记入历史，Agent 不再报的话之后按结果未知处理", "cmd", cmdID, "attempts", len(delays)+1)
	}()
}

// persistResult 持久化指令执行结果。reporter 是回报方的集群：非空且历史里这条指令属于另一个集群时
// 返回 command.ErrNotOwnedByCluster，不写入（空串表示不核对）。recorded：历史里有没有这条指令
func (s *Server) persistResult(ctx context.Context, reporter, cmdID string, result *command.Result) (recorded bool, err error) {
	if s.cmdRepo == nil {
		return false, nil
	}

	// 获取现有记录
	history, err := s.cmdRepo.GetByCommandID(ctx, cmdID)
	if err != nil {
		log.ErrorContext(ctx, "读取指令历史失败，执行结果未记入历史", "cmd", cmdID, "err", err)
		return false, err
	}
	if history == nil {
		// 没有历史记录，无需更新：Web 发起的观测查询不写历史（见 command.RecordsHistory），写历史失败的指令也没有
		log.DebugContext(ctx, "指令没有历史记录，跳过", "cmd", cmdID)
		return false, nil
	}
	if reporter != "" && history.ClusterID != "" && history.ClusterID != reporter {
		return true, command.ErrNotOwnedByCluster
	}
	if !slices.Contains(awaitingResult, history.Status) {
		// 已有最终结果：同一条结果的重复回报或重试，不改已存的（结果未知不算最终，迟到的结果照常补上）
		log.DebugContext(ctx, "指令历史已有最终结果，跳过", "cmd", cmdID, "status", history.Status)
		return true, nil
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
		return true, err
	}
	return true, nil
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
