package agentsdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/agentproto"
)

// fakeHandover 每个集群有一批等着；记下回执
type fakeHandover struct {
	settled map[string][]agentproto.MachineReceipt
}

func (f *fakeHandover) TakeBatches(ctx context.Context, clusterID string, wait time.Duration) []agentproto.MachineBatch {
	if clusterID == "empty" {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		<-ctx.Done()
		return nil
	}
	return []agentproto.MachineBatch{{ID: "b1", MachineID: "m1", MachineName: "backup-01", Signal: agentproto.SignalMetrics, ContentType: "application/json", Body: []byte{0, 1, 255}}}
}

func (f *fakeHandover) SettleBatches(clusterID string, receipts []agentproto.MachineReceipt) {
	f.settled[clusterID] = receipts
}

func machineServer(t *testing.T, mode AuthMode, handover *fakeHandover) (*Server, map[string]string) {
	t.Helper()
	directory, tokens := &fakeDirectory{byHash: map[string]*database.Cluster{}}, map[string]string{}
	for _, id := range []string{"c1", "empty"} {
		token, err := clustertoken.Generate()
		if err != nil {
			t.Fatal(err)
		}
		tokens[id] = token.Plaintext
		directory.byHash[token.Hash] = &database.Cluster{ClusterID: id, TokenHash: token.Hash}
	}
	cfg := Config{AuthMode: mode, Clusters: directory, CommandTimeout: 50 * time.Millisecond}
	if handover != nil {
		cfg.Machines = handover
	}
	return NewServer(cfg), tokens
}

func callStation(s *Server, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(agentproto.Header, agentproto.HeaderValue())
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	return rec
}

// 取的是令牌所属集群的；没有时到时候给空的清单；回执记到令牌所属的集群
func TestMachineBatches(t *testing.T) {
	handover := &fakeHandover{settled: map[string][]agentproto.MachineReceipt{}}
	s, tokens := machineServer(t, AuthModeEnforce, handover)
	var got agentproto.MachineBatches
	rec := callStation(s, http.MethodGet, agentproto.PathMachineBatches, tokens["c1"], "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Batches) != 1 {
		t.Fatalf("取到 %s %v", rec.Body, err)
	}
	if want := handover.TakeBatches(t.Context(), "c1", 0)[0]; !reflect.DeepEqual(got.Batches[0], want) {
		t.Errorf("取到 %+v，要 %+v", got.Batches[0], want)
	}
	if rec := callStation(s, http.MethodGet, agentproto.PathMachineBatches, tokens["empty"], ""); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"batches":[]}` {
		t.Errorf("没有时：%d %s", rec.Code, rec.Body)
	}
	if rec := callStation(s, http.MethodPost, agentproto.PathMachineReceipts, tokens["c1"], `{"receipts":[{"id":"b1","outcome":"stored"}]}`); rec.Code != http.StatusNoContent {
		t.Errorf("回执：%d", rec.Code)
	}
	if want := map[string][]agentproto.MachineReceipt{"c1": {{ID: "b1", Outcome: agentproto.OutcomeStored}}}; !reflect.DeepEqual(handover.settled, want) {
		t.Errorf("记下的回执 %+v", handover.settled)
	}
	for _, body := range []string{"{", strings.Repeat(" ", maxReceiptsBody+1) + "{}"} {
		if rec := callStation(s, http.MethodPost, agentproto.PathMachineReceipts, tokens["c1"], body); rec.Code != http.StatusBadRequest {
			t.Errorf("读不懂、太大的回执：%d", rec.Code)
		}
	}
}

// 没带集群令牌的拿不走别人的数据，哪怕核对令牌那一档放宽了；没接上时与旧版一样是 404
func TestMachineBatches_OnlyWithClusterToken(t *testing.T) {
	for _, mode := range []AuthMode{AuthModeEnforce, AuthModeWarn, AuthModeOff} {
		handover := &fakeHandover{settled: map[string][]agentproto.MachineReceipt{}}
		s, _ := machineServer(t, mode, handover)
		for _, c := range []struct{ method, path string }{{http.MethodGet, agentproto.PathMachineBatches + "?cluster_id=c1"}, {http.MethodPost, agentproto.PathMachineReceipts + "?cluster_id=c1"}} {
			if rec := callStation(s, c.method, c.path, "", `{"receipts":[{"id":"b1","outcome":"stored"}]}`); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s：%d", mode, c.path, rec.Code)
			}
		}
		if len(handover.settled) != 0 {
			t.Errorf("%s：没带令牌的回执也算了", mode)
		}
	}
	s, tokens := machineServer(t, AuthModeEnforce, nil)
	if rec := callStation(s, http.MethodGet, agentproto.PathMachineBatches, tokens["c1"], ""); rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}

// 停止时挂着等的当场空手回去，不拖着停止
func TestMachineBatches_StopsAtOnce(t *testing.T) {
	s, tokens := machineServer(t, AuthModeEnforce, &fakeHandover{})
	s.timeout = time.Hour
	done := make(chan int, 1)
	go func() {
		done <- callStation(s, http.MethodGet, agentproto.PathMachineBatches, tokens["empty"], "").Code
	}()
	s.startDrain()
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Errorf("回了 %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("停止时还挂着")
	}
}
