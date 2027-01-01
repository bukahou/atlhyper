package command

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/model_v3/command"
)

// maxProfileBytes 剖析文件的上限（gzip 的 protobuf；常见的几百 KB，超了说明目标异常，不往回传）
const maxProfileBytes = 8 << 20

// profileFetchMargin 抓取时长之外留给连接与传输的时间
const profileFetchMargin = 15 * time.Second

// errNoProfilePort 目标 Pod 的容器上没有名为 pprof 的端口，或 Pod 还没有地址
var errNoProfilePort = errors.New("目标 Pod 没有名为 pprof 的端口")

// profileFetcher 取一个地址的内容（测试替换）
type profileFetcher func(ctx context.Context, url string) ([]byte, error)

// fetchProfileHTTP 直连 Pod 的地址：不跟随跳转（只取这一个地址），读到上限就停
func fetchProfileHTTP(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("剖析端口返回 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProfileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxProfileBytes {
		return nil, fmt.Errorf("剖析文件超过 %d 字节", maxProfileBytes)
	}
	return body, nil
}

// handleCaptureProfile 抓一次剖析：目标只能是指令里那个 Pod，地址与端口都从 K8s 现取（Pod 的地址 + 名为 pprof 的容器端口），
// 不接受参数里的地址（执行方自己守门，不被当成任意地址的代理，G9）。原样交回（base64），解析在 Master
func (s *commandService) handleCaptureProfile(ctx context.Context, cmd *command.Command) (string, error) {
	// 严格解码：多出来的字段（例如一个地址）直接拒绝，不静默忽略
	var params command.CaptureProfileParams
	raw, err := json.Marshal(cmd.Params)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&params); err != nil {
		return "", fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	if err := params.Validate(); err != nil {
		return "", fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	pod, err := s.podRepo.Get(ctx, cmd.Namespace, cmd.Name)
	if err != nil {
		return "", err
	}
	port := int32(0)
	for _, c := range pod.Containers {
		for _, p := range c.Ports {
			if p.Name == command.ProfilePortName && p.ContainerPort > 0 {
				port = p.ContainerPort
				break
			}
		}
		if port != 0 {
			break
		}
	}
	if port == 0 || pod.Status.PodIP == "" {
		return "", errNoProfilePort
	}
	url := fmt.Sprintf("http://%s/debug/pprof/%s", net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(int(port))), params.Path())

	fctx, cancel := context.WithTimeout(ctx, time.Duration(params.Seconds)*time.Second+profileFetchMargin)
	defer cancel()
	fetch := s.fetchProfile
	if fetch == nil {
		fetch = fetchProfileHTTP
	}
	body, err := fetch(fctx, url)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(body), nil
}
