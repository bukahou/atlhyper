// atlhyper_master_v2/agentsdk/command.go
// 处理指令下发（长轮询）
package agentsdk

import (
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/mq/contract"
	"AtlHyper/atlhyper_master/store/database"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/command"
)

// defaultCommandTTL 指令从创建到被 Agent 取走的最长等待时间。
//
// Agent 在线时指令几乎立刻被取走；超过这个时间还没取走，说明 Agent 当时不在线。
// 这样的指令不再下发 —— 否则几小时前点的「重启」会在 Agent 恢复连接的那一刻突然执行。
const defaultCommandTTL = 2 * time.Minute

// 使用 server.go 中定义的 log 变量

// handleCommands 处理指令轮询（各参数见 model_v3/agentproto）
// GET /agent/commands?cluster_id=xxx&topic=ops[&reads=separate] | topic=ops-reads[&check=1]
func (s *Server) handleCommands(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// 已认证时只取令牌所属集群的指令；否则沿用查询参数里自报的
	q := r.URL.Query()
	clusterID := clusterFor(r, q.Get("cluster_id"))
	if clusterID == "" {
		http.Error(w, "cluster_id is required", http.StatusBadRequest)
		return
	}
	take := takeFor(q)
	if _, err := contract.QueuesFor(take); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp := CommandResponse{MaxParallel: s.maxParallel(take)}
	if contract.OnlyReads(take) && q.Has(agentproto.ParamCheck) {
		writeCommandResponse(w, resp)
		return
	}

	// 长轮询等待指令（过期的指令在这里被丢弃，不下发）
	cmd, err := s.waitLiveCommand(r.Context(), clusterID, take)
	if err != nil {
		// 客户端断开连接
		if r.Context().Err() != nil {
			return
		}
		log.ErrorContext(r.Context(), "等待指令出错", "err", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	if cmd != nil {
		resp.HasCommand, resp.Command = true, cmd
		log.DebugContext(r.Context(), "指令已下发", "cmd", cmd.ID, "cluster", clusterID, "action", cmd.Action, "source", cmd.Source)
	}
	writeCommandResponse(w, resp)
}

func writeCommandResponse(w http.ResponseWriter, resp CommandResponse) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// takeFor 请求要取哪些：topic 缺省为 ops；只读的另有人在取时（reads=separate）只取会改集群的
func takeFor(q url.Values) string {
	topic := q.Get("topic")
	if topic == "" {
		topic = mq.TopicOps
	}
	if q.Get(agentproto.ParamReads) == agentproto.ReadsSeparate {
		switch topic {
		case mq.TopicOps:
			return contract.TakeOpsWrites
		case mq.TopicAI:
			return contract.TakeAIWrites
		}
	}
	return topic
}

// ParallelReads 只读指令最多同时在一个集群的 Agent 上跑几条（配置给；没给按一条）
type ParallelReads struct {
	Ops int // 页面的查询
	AI  int // AI 工具的查询
}

// maxParallel 按来取的类给上限；不是取只读指令的为 0（一条一条做）
func (s *Server) maxParallel(take string) int {
	switch take {
	case contract.TakeOpsReads:
		return max(1, s.parallel.Ops)
	case contract.TakeAIReads:
		return max(1, s.parallel.AI)
	}
	return 0
}

// waitLiveCommand 长轮询取下一条仍有效的指令；途中遇到过期的判超时、已撤回或不该再下发的丢掉，继续取下一条。
// 整个调用的等待时间不超过 s.timeout（Agent 的 HTTP 超时按它设定）。
// 返回的指令已在历史里记为执行中（claim）：从这里起撤不掉。取出来却没能交的（连接已断、核对或写库出错）放回队列
func (s *Server) waitLiveCommand(ctx context.Context, clusterID, take string) (*command.Command, error) {
	deadline := time.Now().Add(s.timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, nil
		}
		cmd, err := s.waitCommand(ctx, clusterID, take, remaining)
		if err != nil || cmd == nil {
			return nil, err
		}
		if ctx.Err() != nil { // 来取的连接已经断了：交不出去，留给下一次
			s.returnCommand(clusterID, take, cmd)
			return nil, ctx.Err()
		}
		if age := time.Since(cmd.CreatedAt); age > s.commandTTL() {
			s.expireCommand(cmd, age)
			continue
		}
		deliver, err := s.claim(ctx, cmd)
		if err != nil {
			s.returnCommand(clusterID, take, cmd)
			return nil, err
		}
		if deliver {
			return cmd, nil
		}
	}
}

// waitCommand 等下一条指令；主控开始停止时当场空手回去（当作这一次没有指令）
func (s *Server) waitCommand(ctx context.Context, clusterID, take string, timeout time.Duration) (*command.Command, error) {
	if s.draining == nil {
		return s.bus.WaitCommand(ctx, clusterID, take, timeout)
	}
	waiting, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.draining, cancel)()
	cmd, err := s.bus.WaitCommand(waiting, clusterID, take, timeout)
	if err != nil && ctx.Err() == nil && s.draining.Err() != nil {
		return nil, nil
	}
	return cmd, err
}

// DeliveryGate 会改集群的指令交给 Agent 之前再问一次：下发它的理由现在还在不在（actions.PlanService 满足）
type DeliveryGate interface {
	// AllowDelivery 还该交出去时为 true；不该时由它自己记下原因，这里撤回、丢弃。
	// 不是它管的指令（不是方案下发的）为 true；核对不了时返回错误，这一次不交
	AllowDelivery(ctx context.Context, cmdID string) (bool, error)
}

// claim 交给 Agent 之前：先问还该不该下发，再把历史从等待中记为执行中。与撤回竞争同一行历史，只有一个会成——
// 占到了为 true；已被撤回的为 false（丢弃）。不留痕的查询没有历史，直接交。
// 会改集群的指令必须占到：读写历史出错时返回错误，⛔ 不交出去；只读的照常交（只是这一条的历史不准）
func (s *Server) claim(ctx context.Context, cmd *command.Command) (bool, error) {
	if s.cmdRepo == nil || !command.RecordsHistory(cmd.Action, cmd.Source) {
		return true, nil
	}
	write := command.IsWriteAction(cmd.Action)
	if s.gate != nil {
		allowed, err := s.gate.AllowDelivery(ctx, cmd.ID)
		switch {
		case err != nil && write:
			return false, fmt.Errorf("核对指令 %s 还该不该下发: %w", cmd.ID, err)
		case err != nil:
			log.WarnContext(ctx, "只读指令没能核对还该不该下发，照常交给 Station", "cmd", cmd.ID, "err", err)
		case !allowed:
			log.InfoContext(ctx, "指令不该再下发，没有交给 Station", "cmd", cmd.ID, "action", cmd.Action)
			if _, err := s.cmdRepo.Revoke(ctx, cmd.ID, "交给 Station 之前核对出不该再下发，已撤回，没有执行", time.Now()); err != nil {
				log.ErrorContext(ctx, "指令没有交出去，历史没能记成已撤回", "cmd", cmd.ID, "err", err)
			}
			s.bus.WithdrawCommand(cmd.ID)
			return false, nil
		}
	}
	claim, err := s.cmdRepo.Claim(ctx, cmd.ID, time.Now())
	switch {
	case err != nil && write:
		return false, fmt.Errorf("记指令 %s 已取走: %w", cmd.ID, err)
	case err != nil:
		log.WarnContext(ctx, "只读指令没能记成已取走，照常交给 Station", "cmd", cmd.ID, "err", err)
		return true, nil
	case claim == database.CommandClaimed, claim == database.CommandClaimNoRecord && !write:
		return true, nil
	case claim == database.CommandClaimNoRecord:
		log.ErrorContext(ctx, "会改集群的指令没有历史，没有交给 Station", "cmd", cmd.ID, "action", cmd.Action)
	default:
		log.InfoContext(ctx, "指令已被撤回，没有交给 Station", "cmd", cmd.ID, "action", cmd.Action)
	}
	s.bus.WithdrawCommand(cmd.ID)
	return false, nil
}

// returnCommand 取出来却没能交的放回队列；放不回去的由等待方到时限按结果未知处理
func (s *Server) returnCommand(clusterID, take string, cmd *command.Command) {
	if err := s.bus.ReturnCommand(clusterID, take, cmd); err != nil {
		log.Error("没能交出去的指令放不回队列", "cmd", cmd.ID, "err", err)
	}
}

func (s *Server) commandTTL() time.Duration {
	if s.cmdTTL > 0 {
		return s.cmdTTL
	}
	return defaultCommandTTL
}

// expireCommand 把过期指令判为失败：唤醒同步等待方，并把历史记录标成 timeout
func (s *Server) expireCommand(cmd *command.Command, age time.Duration) {
	reason := fmt.Sprintf("指令已过期：创建后 %s 才被 Station 取到（上限 %s），未执行",
		age.Round(time.Second), s.commandTTL())
	log.Warn("丢弃过期指令", "cmd", cmd.ID, "cluster", cmd.ClusterID, "action", cmd.Action, "age", age.Round(time.Second))

	result := &command.Result{CommandID: cmd.ID, Success: false, Error: reason}
	if _, err := s.bus.AckCommand(cmd.ClusterID, cmd.ID, result); err != nil {
		log.Error("确认过期指令失败", "cmd", cmd.ID, "err", err)
	}
	s.persistExpired(cmd.ID, reason)
}
