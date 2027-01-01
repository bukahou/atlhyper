package agentsdk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/service/machineintake"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

type oneCluster struct{}

func (oneCluster) NodeNames(context.Context, string) ([]string, bool, error) { return nil, true, nil }

// 从机器到采集器走一遍，两边都是真的：主控的转交、Station 的来取与转交；采集器是假的。
// 回执半路丢了、机器重送的，采集器只收到一遍
func TestMachineData_EndToEnd(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	svc, err := machines.NewMachineService(t.Context(), db.Machine, db.MachineItem, db.MachineUpdate, oneCluster{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	backup, _, err := svc.Add(t.Context(), "c1", "backup-01", false, machines.NothingMore(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	s, tokens := machineServer(t, AuthModeEnforce, nil)
	s.machines, s.timeout = svc, 200*time.Millisecond
	var loseReceipts atomic.Bool
	master := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == agentproto.PathMachineReceipts && loseReceipts.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		s.Handler().ServeHTTP(w, r)
	}))
	defer master.Close()
	var got []string
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Header.Get(machine.HeaderHost)+" "+string(body))
	}))
	defer collector.Close()
	client := gateway.NewMasterGateway(master.URL, "c1", tokens["c1"], 5*time.Second)
	forwarder := machineintake.NewForwarder(collector.Listener.Addr().String(), collector.Listener.Addr().String())
	round := func() error {
		batches, err := client.TakeMachineBatches(t.Context())
		if err != nil {
			return err
		}
		return client.SettleMachineBatches(t.Context(), forwarder.Forward(t.Context(), batches))
	}
	send := func(body string, patience time.Duration) machines.UploadResult {
		ctx, cancel := context.WithTimeout(t.Context(), patience)
		defer cancel()
		return svc.Receive(ctx, backup, machines.Upload{Signal: agentproto.SignalMetrics, ContentType: "application/x-protobuf", Size: int64(len(body)), Body: strings.NewReader(body)})
	}

	if result := send("a", time.Second); result != machines.UploadNoStation {
		t.Errorf("Station 还没来取过：%v", result)
	}
	if err := round(); err != nil { // 没有数据：等一会儿空手回去
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				if err := round(); err != nil && !loseReceipts.Load() {
					t.Error(err)
					return
				}
			}
		}
	}()
	if result := send("a", 5*time.Second); result != machines.UploadStored {
		t.Errorf("送到了：%v", result)
	}
	loseReceipts.Store(true)
	if result := send("b", 300*time.Millisecond); result != machines.UploadLater {
		t.Errorf("回执丢了，不能说收下了：%v", result)
	}
	loseReceipts.Store(false)
	if result := send("b", 5*time.Second); result != machines.UploadStored {
		t.Errorf("重送：%v", result)
	}
	close(stop)
	<-done
	if want := "machine/backup-01 a,machine/backup-01 b"; strings.Join(got, ",") != want {
		t.Errorf("采集器收到 %q，要 %q", got, want)
	}
}

// 旧的主控没有这个地址：Station 认得出来，不当成出错
func TestMachineBatches_OldMaster(t *testing.T) {
	s, tokens := machineServer(t, AuthModeEnforce, nil)
	old := httptest.NewServer(s.Handler())
	defer old.Close()
	if _, err := gateway.NewMasterGateway(old.URL, "c1", tokens["c1"], time.Second).TakeMachineBatches(t.Context()); !errors.Is(err, gateway.ErrMachinesUnsupported) {
		t.Errorf("得到 %v", err)
	}
}
