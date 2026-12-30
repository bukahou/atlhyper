package podintake

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/peer"

	"AtlHyper/atlhyper_agent/samenode"
)

// origin 一条连接是从哪来的
type origin struct {
	address netip.Addr
	isPod   bool // 假的是机器自己的地址：用机器网络的 Pod，或机器上的程序
}

// gate 看一条刚连上的连接收不收
type gate struct {
	find   func(netip.Addr) (samenode.Where, error)
	logger *zap.Logger

	mu       sync.Mutex
	refused  int // 上一次写日志之后又拒绝了几条
	lastTold time.Time
}

// tellEvery 拒绝了多久写一行日志：局域网里有人一直来连时不刷满
const tellEvery = time.Minute

// admit 不收的由调用方当场断开
func (g *gate) admit(conn net.Conn) (origin, error) {
	from, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return origin{}, g.refuse(conn.RemoteAddr().String(), err)
	}
	address := from.Addr().Unmap()
	where, why := g.find(address)
	switch where {
	case samenode.TheMachine:
		return origin{address: address}, nil
	case samenode.APod:
		return origin{address: address, isPod: true}, nil
	}
	return origin{}, g.refuse(address.String(), why)
}

func (g *gate) refuse(from string, why error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refused++
	if now := time.Now(); now.Sub(g.lastTold) >= tellEvery {
		g.logger.Warn("拒绝了不是这台机器上来的连接。这台机器上的 Pod 也被拒绝的话，是认不出这个集群的网络：让应用直接送 Station（agent.applications.route=station）",
			zap.String("from", from), zap.Error(why), zap.Int("connections", g.refused))
		g.lastTold, g.refused = now, 0
	}
	return fmt.Errorf("不收从 %s 来的连接：%w", from, why)
}

// guard 看着一个 HTTP 的口：交出去的都是收的
func (g *gate) guard(listener net.Listener) net.Listener { return guarded{listener, g} }

type guarded struct {
	net.Listener
	gate *gate
}

func (l guarded) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if from, err := l.gate.admit(conn); err == nil {
			return admitted{conn, from}, nil
		}
		_ = conn.Close()
	}
}

type admitted struct {
	net.Conn
	from origin
}

// rememberOrigin 给 http.Server 的 ConnContext：这条连接上的每个请求都带着它是从哪来的
func rememberOrigin(ctx context.Context, conn net.Conn) context.Context {
	if c, ok := conn.(admitted); ok {
		return context.WithValue(ctx, originKey{}, c.from)
	}
	return ctx
}

type originKey struct{}

// originOf 送来这一批的连接是从哪来的；不是经 gate 进来的回 false
func originOf(ctx context.Context) (origin, bool) {
	if from, ok := ctx.Value(originKey{}).(origin); ok {
		return from, true
	}
	if p, ok := peer.FromContext(ctx); ok {
		if info, ok := p.AuthInfo.(connectionInfo); ok {
			return info.from, true
		}
	}
	return origin{}, false
}

// handshake gRPC 的口由官方的接收器自己开，能插手的最早一处是握手：在读第一个字节之前。不加密，只看从哪来
type handshake struct {
	credentials.TransportCredentials
	gate *gate
}

func (g *gate) credentials() credentials.TransportCredentials {
	return handshake{insecure.NewCredentials(), g}
}

func (h handshake) ServerHandshake(conn net.Conn) (net.Conn, credentials.AuthInfo, error) {
	from, err := h.gate.admit(conn)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, connectionInfo{credentials.CommonAuthInfo{SecurityLevel: credentials.NoSecurity}, from}, nil
}

func (h handshake) Clone() credentials.TransportCredentials {
	return handshake{h.TransportCredentials.Clone(), h.gate}
}

type connectionInfo struct {
	credentials.CommonAuthInfo
	from origin
}

func (connectionInfo) AuthType() string { return "atlhyper-same-node" }
