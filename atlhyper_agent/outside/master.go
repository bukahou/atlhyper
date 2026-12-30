package outside

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

const (
	askTimeout = 20 * time.Second
	maxAnswer  = 64 << 10
)

// master 主控：问收什么，报现在怎样。数据由采集器自己送
type master struct {
	address, token string
	client         *http.Client
}

func newMaster(address, token string) *master {
	return &master{address: strings.TrimRight(address, "/"), token: token, client: &http.Client{Timeout: askTimeout, CheckRedirect: stayHere}}
}

// stayHere 不跟着转到别处去：主控说一句就能让这台机器去连内网里任何一个地址
func stayHere(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// plan 现在要收什么
func (m *master) plan(ctx context.Context) (machine.Plan, error) {
	answer, err := m.do(ctx, http.MethodGet, machine.PlanPath, nil)
	if err != nil {
		return machine.Plan{}, err
	}
	return machine.ParsePlan(answer)
}

// report 报现在怎样
func (m *master) report(ctx context.Context, report string) error {
	_, err := m.do(ctx, http.MethodPost, machine.ReportPath, strings.NewReader(report))
	return err
}

// status 主控现在怎样看这台机器：几行「键=值」（主控的 machine_door.go）
func (m *master) status(ctx context.Context) (map[string]string, error) {
	answer, err := m.do(ctx, http.MethodGet, machine.StatusPath, nil)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for line := range strings.Lines(answer) {
		key, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		values[key] = value
	}
	return values, nil
}

func (m *master) do(ctx context.Context, method, path string, body io.Reader) (string, error) {
	req, err := http.NewRequestWithContext(ctx, method, m.address+path, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("User-Agent", "atlhyper-agent/"+buildinfo.Version())
	if body != nil {
		req.Header.Set("Content-Type", "text/plain")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return "", err
	}
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("主控对 %s 回了 %s", path, resp.Status)
	}
	return string(answer), nil
}
