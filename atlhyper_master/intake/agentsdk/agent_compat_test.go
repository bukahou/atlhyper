package agentsdk

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/command"
)

// 升级时两边会错开几分钟：回报结果这一条，新旧四种组合都要能用。协议版本没有变，区别只在状态码：
// 新版 Master 没存下回 503、已清理回 410；旧版 Master 没存下也回 200、自己重试。
// 新版 Agent 按状态码决定留不留着再报；旧版 Agent 当场最多报 4 次，之后就放下

// agentV1Report 旧版 Agent 的回报：不是 200 / 202 就当场再报，最多 4 次，之后放下。返回报了几次、收没收下
func agentV1Report(t *testing.T, url string, body command.Result) (tries int, accepted bool) {
	t.Helper()
	gw := gateway.NewMasterGateway(url, "c1", "", 5*time.Second)
	for tries = 1; tries <= 4; tries++ {
		if gw.ReportResult(context.Background(), &body) == nil {
			return tries, true
		}
	}
	return 4, false
}

func TestReportCompat_NewMaster(t *testing.T) {
	result := command.Result{CommandID: "cmd-1", Success: true}
	t.Run("新版 Agent：没存下就留着，存下为止；已清理的明确不再报", func(t *testing.T) {
		repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 2}
		s, _ := newResultServer(t, repo, []time.Duration{time.Hour}) // 后台重试不参与
		srv := httptest.NewServer(s.Handler())
		defer srv.Close()
		gw := gateway.NewMasterGateway(srv.URL, "c1", "", 5*time.Second)
		for i := 0; i < 2; i++ {
			if err := gw.ReportResult(context.Background(), &result); err == nil || gateway.ResultRefusedForGood(err) {
				t.Fatalf("没存下：应报错、以后还能再报：%v", err)
			}
		}
		if err := gw.ReportResult(context.Background(), &result); err != nil {
			t.Fatalf("存下了：%v", err)
		}
		if row, _ := repo.snapshot(); row.Status != command.StatusSuccess {
			t.Errorf("历史：%s", row.Status)
		}
		if err := gw.ReportResult(context.Background(), &command.Result{CommandID: "cmd-gone", Success: true}); !gateway.ResultRefusedForGood(err) {
			t.Errorf("已清理的：应明确不会再收：%v", err)
		}
	})
	t.Run("旧版 Agent：报 4 次就放下，由后台重试存下", func(t *testing.T) {
		repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 4}
		s, _ := newResultServer(t, repo, nil)
		s.persistRetryDelays = []time.Duration{50 * time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}
		srv := httptest.NewServer(s.Handler())
		defer srv.Close()
		agentV1Report(t, srv.URL, result)
		s.persistRetries.Wait()
		if row, _ := repo.snapshot(); row.Status != command.StatusSuccess {
			t.Errorf("旧版 Agent 放下之后后台应存下：%s", row.Status)
		}
	})
}

// 旧版 Master：不管存没存下都回 200。新版、旧版 Agent 都当作收下，不会反复报
func TestReportCompat_OldMaster(t *testing.T) {
	got := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v, ok := agentproto.Parse(r.Header.Get(agentproto.Header)); !ok || v > 1 {
			w.WriteHeader(http.StatusUpgradeRequired) // 旧版 Master 只认不高于自己（1）的协议版本
			return
		}
		got++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	result := command.Result{CommandID: "cmd-1", Success: true}
	if err := gateway.NewMasterGateway(srv.URL, "c1", "", 5*time.Second).ReportResult(context.Background(), &result); err != nil || got != 1 {
		t.Errorf("新版 Agent：%v，报了 %d 次", err, got)
	}
	if tries, ok := agentV1Report(t, srv.URL, result); !ok || tries != 1 {
		t.Errorf("旧版 Agent：报了 %d 次，%v", tries, ok)
	}
}
