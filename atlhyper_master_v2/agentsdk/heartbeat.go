// atlhyper_master_v2/agentsdk/heartbeat.go
// 处理 Agent 心跳
// 数据处理通过 Processor 层
package agentsdk

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"AtlHyper/model_v3/agent"
)

// 心跳的请求体只有版本号，给一个很小的上限
const (
	maxHeartbeatBody = 1 << 10
	maxVersionLen    = 64
)

// truncateVersion 版本号只用来显示，超长的截断，不让一个 Agent 往内存里塞大字符串
func truncateVersion(v string) string {
	if len(v) > maxVersionLen {
		return v[:maxVersionLen]
	}
	return v
}

// 使用 server.go 中定义的 log 变量

// handleHeartbeat 处理心跳请求
// POST /agent/heartbeat
// Header: X-Cluster-ID
func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// 已认证时用令牌的集群；否则沿用请求头里自报的
	clusterID := clusterFor(r, r.Header.Get("X-Cluster-ID"))
	if clusterID == "" {
		http.Error(w, "X-Cluster-ID header is required", http.StatusBadRequest)
		return
	}

	// 请求体可选：旧版 Agent 不带，版本按空处理；带了但读不懂的照样记心跳，版本为空
	var hb agent.HeartbeatRequest
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, maxHeartbeatBody)).Decode(&hb); err != nil && !errors.Is(err, io.EOF) {
			log.WarnContext(r.Context(), "心跳请求体读不懂，按没有版本处理", "cluster", clusterID, "err", err)
			hb = agent.HeartbeatRequest{}
		}
	}

	// 通过 Processor 处理心跳
	if err := s.processor.ProcessHeartbeat(clusterID, truncateVersion(hb.Version)); err != nil {
		log.ErrorContext(r.Context(), "处理心跳失败", "err", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	s.authStatus.record(clusterID, identityFrom(r).authenticated)

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(HeartbeatResponse{Status: "ok"})
}
