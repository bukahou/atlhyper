// Package netcheck sdk.NetClient 的实现：从 Agent 自己往外建连接，看连不连得上
package netcheck

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"k8s.io/client-go/rest"

	"AtlHyper/atlhyper_agent_v2/sdk"
)

// maxAnswerBody API server 的回应最多读多少（健康检查只有几个字，不关心内容）
const maxAnswerBody = 4 << 10

type client struct {
	dialer net.Dialer
	api    *http.Client
}

// NewClient 创建；config 是 K8s 客户端的配置（身份、证书与它相同）
func NewClient(config *rest.Config) (sdk.NetClient, error) {
	direct, err := directConfig(config)
	if err != nil {
		return nil, err
	}
	httpClient, err := rest.HTTPClientFor(direct)
	if err != nil {
		return nil, fmt.Errorf("直连 API server 的客户端: %w", err)
	}
	return &client{api: httpClient}, nil
}

// directConfig 直连某一个 API server 用的配置：证书按平时用的那个地址核对（各台的证书里都有它），
// 不受 K8s 客户端的限流与代理影响
func directConfig(config *rest.Config) (*rest.Config, error) {
	direct := rest.CopyConfig(config)
	if direct.ServerName == "" && !direct.Insecure {
		base, _, err := rest.DefaultServerUrlFor(config)
		if err != nil {
			return nil, fmt.Errorf("API server 的地址: %w", err)
		}
		direct.ServerName = base.Hostname()
	}
	direct.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	return direct, nil
}

func (c *client) DialTCP(ctx context.Context, address string) error {
	conn, err := c.dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return ignoreCloseError(conn)
}

func (c *client) DialTLS(ctx context.Context, address string) error {
	conn, err := c.dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	// 只为让对方好好收尾：不核对证书，也不经这条连接发任何内容
	session := tls.Client(conn, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // 见上
	if err := session.HandshakeContext(ctx); err != nil {
		return ignoreCloseError(conn)
	}
	return ignoreCloseError(session)
}

// ignoreCloseError 已经连上了：断开时的错误与连不连得上无关
func ignoreCloseError(conn net.Conn) error {
	_ = conn.Close()
	return nil
}

func (c *client) GetAPIServer(ctx context.Context, address, path, exclude string) (int, error) {
	target := url.URL{Scheme: "https", Host: address, Path: path}
	if exclude != "" {
		target.RawQuery = url.Values{"exclude": {exclude}}.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return 0, err
	}
	req.Close = true // 每次新建连接：不受上一次留下的断掉的连接影响
	resp, err := c.api.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswerBody)); err != nil {
		return 0, err
	}
	return resp.StatusCode, nil
}

func (c *client) LookupHost(ctx context.Context, server, name string) (int, error) {
	resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return c.dialer.DialContext(ctx, network, server)
	}}
	addrs, err := resolver.LookupHost(ctx, name)
	return len(addrs), err
}
