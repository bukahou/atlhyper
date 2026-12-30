package outside

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
)

// ports 收应用的一对端口：HTTP 与 gRPC
type ports struct{ http, grpc int }

// standardPorts OpenTelemetry 标准的一对；有人占了就换前面加一位数的
var standardPorts = []ports{{4318, 4317}, {14318, 14317}, {24318, 24317}}

// choosePorts 开在哪一对：先用原来的，应用已经在往那里送；哪一对都有人占时 ok 为假
func choosePorts(before ...ports) (chosen ports, ok bool) {
	for _, pair := range append(before, standardPorts...) {
		if pair.http != 0 && pair.grpc != 0 && isFree(pair.http) && isFree(pair.grpc) {
			return pair, true
		}
	}
	return ports{}, false
}

func isFree(port int) bool {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	return listener.Close() == nil
}

// readPorts、keepPorts 开在哪一对记在盘上，下次还用它
func readPorts(file string) (p ports) {
	content, err := os.ReadFile(file)
	if err != nil {
		return ports{}
	}
	if _, err := fmt.Sscanf(string(content), "%d %d", &p.http, &p.grpc); err != nil {
		return ports{}
	}
	return p
}

func keepPorts(file string, p ports) error {
	return os.WriteFile(file, fmt.Appendf(nil, "%d %d\n", p.http, p.grpc), 0o600)
}

// dockerBridge Docker 网桥的地址，容器里的应用连得到（host-gateway 指的就是它）；现在没有的为空：Docker 起来过才有。
// known 是装的时候 Docker 自己说的
func dockerBridge(known string) string {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, address := range addresses {
		if own, ok := address.(*net.IPNet); ok && known != "" && own.IP.String() == known {
			return known
		}
	}
	bridge, err := net.InterfaceByName("docker0")
	if err != nil {
		return ""
	}
	if addresses, err = bridge.Addrs(); err != nil {
		return ""
	}
	for _, address := range addresses {
		if own, err := netip.ParsePrefix(address.String()); err == nil && own.Addr().Is4() && own.Addr().IsPrivate() {
			return own.Addr().String()
		}
	}
	return ""
}
