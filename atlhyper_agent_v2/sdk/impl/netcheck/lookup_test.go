package netcheck

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/rest"
)

// fakeDNS 一个只会答一种结果的 DNS 服务器；silent 时收下不答。返回地址与收到的名字
func fakeDNS(t *testing.T, rcode byte, silent bool) (string, func() []string) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	var mu sync.Mutex
	var asked []string
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			name, end := "", 12
			for buf[end] != 0 {
				size := int(buf[end])
				name += string(buf[end+1:end+1+size]) + "."
				end += size + 1
			}
			end += 5 // 结尾的 0、类型、类
			mu.Lock()
			asked = append(asked, name)
			mu.Unlock()
			if silent || n < end {
				continue
			}
			answer := append([]byte(nil), buf[:end]...)
			answer[2], answer[3] = 0x81, 0x80|rcode
			binary.BigEndian.PutUint16(answer[6:], 0)
			binary.BigEndian.PutUint16(answer[10:], 0) // 不带附加段
			if rcode == 0 && binary.BigEndian.Uint16(buf[end-4:]) == 1 {
				binary.BigEndian.PutUint16(answer[6:], 1)
				answer = append(answer, 0xC0, 12, 0, 1, 0, 1, 0, 0, 0, 5, 0, 4, 10, 96, 0, 1)
			}
			_, _ = conn.WriteTo(answer, from)
		}
	}()
	return conn.LocalAddr().String(), func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), asked...) }
}

// 只问给的那个服务器、只问写全的那个名字（不拼搜索域）；说没有这个名字、不答，各是各的错
func TestLookupHost(t *testing.T) {
	const name = "kubernetes.default.svc.cluster.local."
	c := newTestClient(t, &rest.Config{Host: "https://127.0.0.1:1", TLSClientConfig: rest.TLSClientConfig{Insecure: true}})
	server, asked := fakeDNS(t, 0, false)
	if n, err := c.LookupHost(t.Context(), server, name); err != nil || n != 1 {
		t.Errorf("答了 %d 个，错误 %v", n, err)
	}
	for _, got := range asked() {
		if got != name {
			t.Errorf("问的名字是 %q", got)
		}
	}
	missing, _ := fakeDNS(t, 3, false)
	var dnsErr *net.DNSError
	if _, err := c.LookupHost(t.Context(), missing, name); !errors.As(err, &dnsErr) || !dnsErr.IsNotFound {
		t.Errorf("没有这个名字：%v", err)
	}
	silent, _ := fakeDNS(t, 0, true)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if _, err := c.LookupHost(ctx, silent, name); !errors.As(err, &dnsErr) || !dnsErr.IsTimeout || time.Since(begin) > 2*time.Second {
		t.Errorf("不答：%v，用了 %v", err, time.Since(begin))
	}
}
