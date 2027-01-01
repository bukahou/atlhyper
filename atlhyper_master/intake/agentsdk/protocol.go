// atlhyper_master_v2/agentsdk/protocol.go
// 代理协议版本：入口按版本放行或拒绝，并记下各集群最近一次的协议版本与被拒情况（集群管理页显示）
package agentsdk

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"AtlHyper/model_v3/agentproto"
)

// MinAgentProtocol 主控接受的最低代理协议版本（含）。抬高之前先在集群管理页确认各集群的代理都已不低于新下限；
// 抬高之后更旧的代理一律 426 拒收，只为更旧版本留的兼容分支随之可以删掉
const MinAgentProtocol = 1

// checkAgentProtocol 按版本头判断接不接受（接受 [minVersion, masterVersion]）：返回读出的版本（读不出为 0）与拒绝（nil = 接受）
func checkAgentProtocol(header string, minVersion, masterVersion int) (int, *agentproto.Rejection) {
	version, ok := agentproto.Parse(header)
	reject := func(code, reason string) (int, *agentproto.Rejection) {
		return version, &agentproto.Rejection{
			Code:          code,
			Error:         fmt.Sprintf("%s (agent %d, accepted %d..%d)", reason, version, minVersion, masterVersion),
			AgentVersion:  version,
			MinVersion:    minVersion,
			MasterVersion: masterVersion,
		}
	}
	switch {
	case !ok:
		return reject(agentproto.CodeMissing, "agent protocol header missing or unreadable")
	case version < minVersion:
		return reject(agentproto.CodeTooOld, "agent protocol too old, upgrade the agent")
	case version > masterVersion:
		return reject(agentproto.CodeTooNew, "agent protocol newer than master, upgrade the master")
	}
	return version, nil
}

// requireProtocol 只接受协议版本在 [下限, 主控自己的版本] 里的代理请求：不带、读不懂或在范围外 → 426 + 错误码，
// ⛔ 不按零值继续处理。放在认证之后：被拒的记到令牌所属的集群名下（告警 / 关闭模式下按自报的，与心跳同一口径），
// 没通过认证的请求不会让管理页上别的集群显示被拒
func (s *Server) requireProtocol(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clusterID := clusterFor(r, firstNonEmpty(selfReportedClusterIDs(r)))
		version, rejection := checkAgentProtocol(r.Header.Get(agentproto.Header), s.minProtocolOrDefault(), agentproto.Version)
		if rejection != nil {
			s.protocolStatus.recordRejection(clusterID, *rejection)
			if s.warnings == nil || s.warnings.allow("protocol|"+clusterID+"|"+rejection.Code) {
				log.Warn("代理协议版本不在接受范围内，已拒绝", "cluster", clusterID, "path", r.URL.Path,
					"code", rejection.Code, "agentVersion", rejection.AgentVersion,
					"minVersion", rejection.MinVersion, "masterVersion", rejection.MasterVersion)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUpgradeRequired)
			json.NewEncoder(w).Encode(rejection)
			return
		}
		if s.protocolStatus.recordAccepted(clusterID, version) {
			log.Info("代理协议版本", "cluster", clusterID, "version", version,
				"minVersion", s.minProtocolOrDefault(), "masterVersion", agentproto.Version)
		}
		next(w, r)
	}
}

func (s *Server) minProtocolOrDefault() int {
	if s.minProtocol > 0 {
		return s.minProtocol
	}
	return MinAgentProtocol
}

// ==================== 各集群的协议版本 ====================

// agentProtocolState 一个集群的代理最近一次的协议情况
type agentProtocolState struct {
	version    int                   // 最近一次被接受的协议版本；0 = 主控这次启动后还没接受过
	rejected   *agentproto.Rejection // 最近一次因协议版本被拒；之后又被接受时清空
	rejectedAt time.Time
}

// ProtocolStatusTracker 记录每个集群代理的协议版本与被拒情况，供管理页显示。只在内存里，主控重启后从下一次请求重新记
type ProtocolStatusTracker struct {
	mu        sync.RWMutex
	now       func() time.Time
	byCluster map[string]agentProtocolState
}

// NewProtocolStatusTracker 创建协议版本记录器
func NewProtocolStatusTracker(now func() time.Time) *ProtocolStatusTracker {
	if now == nil {
		now = time.Now
	}
	return &ProtocolStatusTracker{now: now, byCluster: make(map[string]agentProtocolState)}
}

// recordAccepted 记下被接受的版本并清掉被拒；返回这个集群的版本是否第一次见到或变了（调用方据此记一条 INFO）
func (t *ProtocolStatusTracker) recordAccepted(clusterID string, version int) (changed bool) {
	if t == nil || clusterID == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	prev, known := t.byCluster[clusterID]
	if known && prev.version == version && prev.rejected == nil {
		return false
	}
	t.makeRoom(clusterID, known)
	t.byCluster[clusterID] = agentProtocolState{version: version}
	return !known || prev.version != version
}

// recordRejection 记下一次被拒；之前被接受的版本留着（管理页能看出「原来是几、现在被拒」）
func (t *ProtocolStatusTracker) recordRejection(clusterID string, rejection agentproto.Rejection) {
	if t == nil || clusterID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	prev, known := t.byCluster[clusterID]
	t.makeRoom(clusterID, known)
	prev.rejected, prev.rejectedAt = &rejection, t.now().UTC()
	t.byCluster[clusterID] = prev
}

// makeRoom 与认证状态同一个上限：告警模式下集群 ID 是自报的，超过上限清空重来
func (t *ProtocolStatusTracker) makeRoom(clusterID string, known bool) {
	if !known && len(t.byCluster) >= authStatusMaxClusters {
		t.byCluster = make(map[string]agentProtocolState)
	}
}

// AgentProtocol 该集群代理最近一次的协议情况：version 是最近一次被接受的版本（0 = 主控这次启动后还没接受过）；
// rejected 是最近一次因协议版本被拒（nil = 没有，或之后又被接受了），rejectedAt 是那一次的时刻（UTC）
func (t *ProtocolStatusTracker) AgentProtocol(clusterID string) (version int, rejected *agentproto.Rejection, rejectedAt time.Time) {
	if t == nil {
		return 0, nil, time.Time{}
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	state := t.byCluster[clusterID]
	if state.rejected != nil {
		copied := *state.rejected
		return state.version, &copied, state.rejectedAt
	}
	return state.version, nil, time.Time{}
}
