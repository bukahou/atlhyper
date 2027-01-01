package agentsdk

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/model_v3/agentproto"
)

// Station 平时一直有几条长轮询在等下一条指令（一次最长一分钟）：停止时让它们当场空手回去，不等满上限
func TestStop_LongPollsReturnAtOnce(t *testing.T) {
	bus := mq.NewCommandBus()
	if err := bus.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Stop() })
	s := NewServer(Config{CommandTimeout: time.Minute, Bus: bus, AuthMode: AuthModeOff})
	srv := httptest.NewUnstartedServer(s.Handler())
	s.httpServer = srv.Config
	srv.Start()
	defer srv.Close()

	type answer struct {
		status int
		resp   CommandResponse
		err    error
	}
	answers := make(chan answer, 2)
	for _, topic := range []string{"ops", "ai"} {
		go func() {
			req, _ := http.NewRequest(http.MethodGet, srv.URL+"/agent/commands?cluster_id=c1&topic="+topic, nil)
			req.Header.Set(agentproto.Header, "1")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				answers <- answer{err: err}
				return
			}
			defer resp.Body.Close()
			a := answer{status: resp.StatusCode}
			a.err = json.NewDecoder(resp.Body).Decode(&a.resp)
			answers <- a
		}()
	}
	time.Sleep(200 * time.Millisecond) // 让两条都等上

	began := time.Now()
	if err := s.Stop(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("停止用了 %v", took)
	}
	for range 2 {
		if a := <-answers; a.err != nil || a.status != http.StatusOK || a.resp.HasCommand {
			t.Errorf("等着的那条得到 %+v", a)
		}
	}
}
