// atlhyper_master_v2/agentsdk/machine_batches.go
// 不在 K8s 里的机器送来的数据交给 Station：它来取（长轮询），交给自己的采集器之后回一声
package agentsdk

import (
	"context"
	"encoding/json"
	"net/http"

	"AtlHyper/model_v3/agentproto"
)

// maxReceiptsBody 回执的请求体上限：一次最多取走几十批，每条不到一百字节
const maxReceiptsBody = 64 << 10

// handleMachineBatches GET /agent/ingest：带回这个集群的机器送来的几批，没有时挂着等
func (s *Server) handleMachineBatches(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := s.machineCluster(w, r, http.MethodGet)
	if !ok {
		return
	}
	// 停止时当场空手回去，与取指令的长轮询一样
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.draining, cancel)()
	resp := agentproto.MachineBatches{Batches: s.machines.TakeBatches(ctx, clusterID, s.timeout)}
	if resp.Batches == nil {
		resp.Batches = []agentproto.MachineBatch{}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		log.DebugContext(r.Context(), "机器的数据没交到 Station 手里，等机器重送", "cluster", clusterID, "err", err)
	}
}

// handleMachineReceipts POST /agent/ingest/ack：取走的几批各自怎样了
func (s *Server) handleMachineReceipts(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := s.machineCluster(w, r, http.MethodPost)
	if !ok {
		return
	}
	var in agentproto.MachineReceipts
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReceiptsBody)).Decode(&in); err != nil {
		http.Error(w, "invalid receipts", http.StatusBadRequest)
		return
	}
	s.machines.SettleBatches(clusterID, in.Receipts)
	w.WriteHeader(http.StatusNoContent)
}

// machineCluster 是哪个集群的 Station。只认令牌说的：别人的机器送来的数据，不能凭请求自报的集群就拿走
func (s *Server) machineCluster(w http.ResponseWriter, r *http.Request, method string) (clusterID string, ok bool) {
	if s.machines == nil {
		http.NotFound(w, r)
		return "", false
	}
	if r.Method != method {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return "", false
	}
	identity := identityFrom(r)
	if !identity.authenticated {
		http.Error(w, "valid cluster token required", http.StatusUnauthorized)
		return "", false
	}
	return identity.clusterID, true
}
