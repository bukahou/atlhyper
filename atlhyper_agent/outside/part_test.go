package outside

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

// 一块起不来（口让人占了）：说得出来，隔一会儿自己再起，口空出来就好了；停下来时停得干净
func TestPart_ComesBackAfterFailure(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff})
	s := testSettings(t, m)
	held, port := freePort(t)
	other, grpcPort := freePort(t)
	_ = other.Close()
	config, err := machineconfig.Here{Master: m.URL, Token: testToken, StateRoot: s.StateRoot, AppsHTTP: port, AppsGRPC: grpcPort}.Apps()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	p := newPart("apps", func(err error) { t.Error(err) })
	done := make(chan struct{})
	go func() { p.keep(ctx); close(done) }()
	p.set(wanted{config: config})
	reach := func(want partState, within time.Duration) {
		t.Helper()
		eventually(t, within, func() error {
			if got := p.state(); got != want {
				return fmt.Errorf("现在 %d，要 %d", got, want)
			}
			return nil
		})
	}
	reach(partFailed, 10*time.Second)
	_ = held.Close()
	reach(partRunning, firstRetry+10*time.Second)
	p.set(wanted{})
	reach(partOff, time.Second)
	cancel()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("停不下来")
	}
	if !isFree(port) {
		t.Error("停了之后口还占着")
	}
}

func freePort(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}
