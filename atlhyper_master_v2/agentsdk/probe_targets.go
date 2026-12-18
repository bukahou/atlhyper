// atlhyper_master_v2/agentsdk/probe_targets.go
// Agent 拉外部探测的配置
package agentsdk

import (
	"encoding/json"
	"net/http"

	"AtlHyper/model_v3/probe"
)

// handleProbeTargets GET /agent/probe-targets：这个集群配置过的域名（其余 Agent 用默认值）
func (s *Server) handleProbeTargets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clusterID := clusterFor(r, r.Header.Get("X-Cluster-ID"))
	if clusterID == "" {
		http.Error(w, "X-Cluster-ID header is required", http.StatusBadRequest)
		return
	}
	resp := probe.TargetsResponse{Targets: []probe.Target{}}
	if s.probeTargets != nil {
		targets, err := s.probeTargets.Targets(r.Context(), clusterID)
		if err != nil {
			log.ErrorContext(r.Context(), "读探测配置失败", "cluster", clusterID, "err", err)
			http.Error(w, "Internal error", http.StatusInternalServerError)
			return
		}
		resp.Targets = append(resp.Targets, targets...)
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		log.WarnContext(r.Context(), "写探测配置响应失败", "cluster", clusterID, "err", err)
	}
}
