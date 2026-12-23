package atlhyper_agent_v2

import (
	"fmt"
	"net/http"
	"time"
)

// healthHandler 健康检查：
//   - /health（存活）：快照循环还在按时完成，卡住就返回 503 让 K8s 重启
//   - /ready：最近一次快照推送成功的时刻（只供查看；Master 不可达时重启 Agent 无济于事，探针不看它）
func (a *Agent) healthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !a.scheduler.Alive(time.Now()) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"stalled","reason":"快照循环超过上限没有完成"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		last := a.scheduler.LastPushOK()
		if last.IsZero() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"not-pushed-yet"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"ok","lastPushAt":%q}`, last.UTC().Format(time.RFC3339))
	})
	return mux
}
