package outside

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

// dockerGate 问 Docker 都从这里过：自己开一个套接字转过去，采集器连的是它。
//
// 有的系统上 Docker 是「有人连它的套接字就起来」（docker.socket）。停掉 Docker 之后，采集器每 3 秒重连一次，会把它又叫起来：
// 这里每次连之前先看它是不是停着的，停着就不连
type dockerGate struct {
	docker string // Docker 自己的套接字
	own    string // 我们开的
	asleep func(context.Context) bool
	client *http.Client

	mu   sync.Mutex
	info dockerInfo // 上一次问到的；连不上之后清掉
}

type dockerInfo struct {
	Root       string `json:"DockerRootDir"`
	LogsDriver string `json:"LoggingDriver"`
}

var errAsleep = errors.New("Docker 停着")

func newDockerGate(docker, own string) *dockerGate {
	g := &dockerGate{docker: docker, own: own, asleep: dockerAsleep}
	if docker != machineconfig.DockerSocket { // 别处的套接字不归 docker.socket 管
		g.asleep = func(context.Context) bool { return false }
	}
	g.client = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return g.dial(ctx) }, MaxIdleConns: 1, IdleConnTimeout: time.Minute,
	}}
	return g
}

// dockerAsleep 套接字开着、Docker 停着：连上去会把它叫起来
func dockerAsleep(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// 每个单元一段「键=值」；没有这个单元的写 inactive
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--property=Id,ActiveState", "docker.socket", "docker.service").Output()
	if err != nil {
		return false
	}
	active := map[string]string{}
	for section := range strings.SplitSeq(string(out), "\n\n") {
		var id, state string
		for line := range strings.Lines(section) {
			switch key, value, _ := strings.Cut(strings.TrimSpace(line), "="); key {
			case "Id":
				id = value
			case "ActiveState":
				state = value
			}
		}
		active[id] = state
	}
	return active["docker.socket"] == "active" && active["docker.service"] != "active"
}

func (g *dockerGate) dial(ctx context.Context) (net.Conn, error) {
	if g.asleep(ctx) {
		return nil, errAsleep
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", g.docker)
}

// serve 开着我们的套接字，直到 ctx 取消
func (g *dockerGate) serve(ctx context.Context) error {
	if err := os.Remove(g.own); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", g.own)
	if err != nil {
		return err
	}
	if err := os.Chmod(g.own, 0o600); err != nil { // 能连它的等于能用 Docker
		return errors.Join(err, listener.Close())
	}
	context.AfterFunc(ctx, func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go g.pass(ctx, conn)
		}
	}()
	return nil
}

func (g *dockerGate) pass(ctx context.Context, from net.Conn) {
	defer from.Close()
	to, err := g.dial(ctx)
	if err != nil {
		return
	}
	defer to.Close()
	done := make(chan struct{}, 2)
	for _, way := range [][2]net.Conn{{to, from}, {from, to}} {
		go func() {
			_, _ = io.Copy(way[0], way[1])
			done <- struct{}{}
		}()
	}
	select { // 有一头断了就都断
	case <-done:
	case <-ctx.Done():
	}
}

// look Docker 现在在不在、连不连得上；在的话它把东西放在哪、日志写成什么
func (g *dockerGate) look(ctx context.Context) (machine.ReadState, dockerInfo) {
	g.mu.Lock()
	defer g.mu.Unlock()
	path := "/_ping"
	if g.info.Root == "" {
		path = "/info"
	}
	answer, err := g.ask(ctx, path)
	if err != nil {
		g.info = dockerInfo{}
		g.client.CloseIdleConnections()
		if errors.Is(err, fs.ErrPermission) {
			return machine.ReadDenied, g.info
		}
		return machine.ReadMissing, g.info
	}
	if path == "/info" {
		var info dockerInfo
		if err := json.Unmarshal(answer, &info); err != nil || !filepath.IsAbs(info.Root) {
			return machine.ReadMissing, dockerInfo{}
		}
		if _, err := os.Stat(filepath.Join(info.Root, "containers")); errors.Is(err, fs.ErrPermission) {
			return machine.ReadDenied, dockerInfo{}
		} else if err != nil {
			return machine.ReadMissing, dockerInfo{}
		}
		g.info = info
	}
	return machine.ReadOK, g.info
}

// root 上一次问到的，Docker 把东西放在哪；没有问到为空
func (g *dockerGate) root() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.info.Root
}

func (g *dockerGate) ask(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err == nil && resp.StatusCode != http.StatusOK {
		err = errors.New("Docker 回了 " + resp.Status)
	}
	return answer, err
}
