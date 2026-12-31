//go:build realmac

package realmac

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
	"AtlHyper/atlhyper_master_v2/model"
)

// placeholder 这一次运行用的假凭证，跑完就没了
const placeholder = "realmac-placeholder-not-a-real-secret"

// localMaster 直接编出来、跑在这台 Mac 上的主控；带着哪一套程序在起来之前换
type localMaster struct {
	built, dir   string
	port         string
	stationURL   string
	clusterToken string // 只有这一次用的
	process      *exec.Cmd
	http         *http.Client
	auth         string
	authUntil    time.Time
}

func newLocalMaster(t *testing.T, built string) *localMaster {
	t.Helper()
	m := &localMaster{built: built, dir: t.TempDir(), http: &http.Client{Timeout: time.Minute}}
	cluster, err := clustertoken.Generate()
	if err != nil {
		t.Fatal(err)
	}
	m.clusterToken = cluster.Plaintext
	m.port = freePort(t)
	m.stationURL = "http://127.0.0.1:" + freePort(t)
	t.Cleanup(m.stop)
	return m
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

func (m *localMaster) url() string { return "http://127.0.0.1:" + m.port }

// carry 换成带着这一套程序的（build.sh 的 carried）
func (m *localMaster) carry(t *testing.T, set string) {
	t.Helper()
	m.stop()
	if err := os.RemoveAll(filepath.Join(m.dir, "machine-agent")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(m.dir, "machine-agent"), os.DirFS(filepath.Join(m.built, "carried", set))); err != nil {
		t.Fatal(err)
	}
	m.start(t)
}

func (m *localMaster) start(t *testing.T) {
	t.Helper()
	said, err := os.OpenFile(filepath.Join(m.built, "master.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer said.Close()
	_, stationPort, _ := net.SplitHostPort(strings.TrimPrefix(m.stationURL, "http://"))
	m.process = exec.Command(filepath.Join(m.built, "master"))
	m.process.Dir, m.process.Stdout, m.process.Stderr = m.dir, said, said
	m.process.Env = append(os.Environ(), "MASTER_GATEWAY_PORT="+m.port, "MASTER_AGENTSDK_PORT="+stationPort, "MASTER_DB_PATH="+filepath.Join(m.dir, "master.db"), "MASTER_BOOTSTRAP_CLUSTER_ID="+clusterID, "MASTER_BOOTSTRAP_AGENT_TOKEN="+m.clusterToken,
		"MASTER_JWT_SECRET="+placeholder, "MASTER_ENCRYPTION_KEY="+placeholder, "MASTER_ADMIN_USERNAME=admin", "MASTER_ADMIN_PASSWORD="+placeholder)
	if err := m.process.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, time.Minute, func() error { return m.get("/api/v2/machines", nil) })
}

func (m *localMaster) stop() {
	if m.process == nil {
		return
	}
	_ = m.process.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() { _ = m.process.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		_ = m.process.Process.Kill()
		<-done
	}
	m.process, m.authUntil = nil, time.Time{}
}

func (m *localMaster) signIn() error {
	var session struct {
		Data struct {
			AccessToken string `json:"accessToken"`
			ExpiresIn   int    `json:"expiresIn"`
		} `json:"data"`
	}
	m.auth, m.authUntil = "", time.Now().Add(time.Hour) // 登录这一次不再登录
	if err := m.call(http.MethodPost, "/api/v2/user/login", map[string]string{"username": "admin", "password": placeholder}, &session); err != nil {
		m.authUntil = time.Time{}
		return err
	}
	m.auth, m.authUntil = session.Data.AccessToken, time.Now().Add(time.Duration(session.Data.ExpiresIn)*time.Second/2)
	return nil
}

func (m *localMaster) get(path string, out any) error {
	return m.call(http.MethodGet, path+"?cluster_id="+clusterID, nil, out)
}

func (m *localMaster) call(method, path string, in, out any) error {
	if time.Now().After(m.authUntil) {
		if err := m.signIn(); err != nil {
			return err
		}
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, m.url()+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.auth != "" {
		req.Header.Set("Authorization", "Bearer "+m.auth)
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%s %s 回了 %d：%.300s", method, path, resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (m *localMaster) detail(t *testing.T, id string) model.MachineView {
	t.Helper()
	var out model.MachineDetail
	if err := m.get("/api/v2/machines/"+id, &out); err != nil {
		t.Fatal(err)
	}
	return out.Machine
}

func eventually(t *testing.T, limit time.Duration, check func() error) {
	t.Helper()
	started := time.Now()
	for {
		err := check()
		if err == nil {
			t.Logf("等了 %s", time.Since(started).Round(time.Second))
			return
		}
		if time.Since(started) > limit {
			t.Fatalf("等了 %s 还是不对：%v", limit, err)
		}
		time.Sleep(2 * time.Second)
	}
}
