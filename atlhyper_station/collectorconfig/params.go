// Package collectorconfig 生成官方采集器（OpenTelemetry Collector contrib）的配置文件。
//
// 对外只有 Render：给一份参数，得到配置文件的内容。部署时在采集器启动之前生成一次，参数变了重新生成。
// 同一个采集器程序放在不同的位置，接的数据不同，配置也不同：一个部署位置一种参数（StationParams、AgentParams）。
package collectorconfig

import (
	"errors"
	"fmt"
	"net"
	"strconv"
)

// Params 一个部署位置的参数。加一个位置：写一种参数类型，实现这两个方法
type Params interface {
	// Validate 核对各个参数，把不对的一次说全
	Validate() error
	// layout 用这些参数拼出整份配置；只在 Validate 通过之后调用
	layout() config
}

// MemoryParams 采集器自己限的内存，要比容器的上限低：到了先拒收、让发送方重试，而不是被系统终止、丢掉手里全部的数据
type MemoryParams struct {
	LimitMiB      int
	SpikeLimitMiB int // 两次检查之间最多可能涨多少；到 LimitMiB 减去它时开始拒收
}

func (p MemoryParams) check() error {
	if p.LimitMiB <= 0 || p.SpikeLimitMiB <= 0 || p.SpikeLimitMiB >= p.LimitMiB {
		return fmt.Errorf("内存上限（%d MiB）与突增余量（%d MiB）都要大于 0，余量要小于上限", p.LimitMiB, p.SpikeLimitMiB)
	}
	return nil
}

// twoThirds 容器日志与抓取的指标在同一个采集器里时，日志用这么多就先停。
//
// 上限是按整个进程算的，两边一样多的话，日志把内存顶上去时指标也一起被拒收，而抓取不会重试，那一次就没了；
// 日志停在文件里等，不会少
func (p MemoryParams) twoThirds() MemoryParams {
	return MemoryParams{LimitMiB: p.LimitMiB * 2 / 3, SpikeLimitMiB: p.SpikeLimitMiB * 2 / 3}
}

// problems 攒着一份参数里不对的地方，最后一次说全
type problems []error

func (p *problems) add(format string, args ...any) { *p = append(*p, fmt.Errorf(format, args...)) }

func (p *problems) check(err error) { *p = append(*p, err) }

func (p problems) join() error { return errors.Join(p...) }

// checkAddress 核对「主机:端口」；what 是报错里怎么称呼它
func checkAddress(what, address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return fmt.Errorf("%s %q 不对，要写成 主机:端口", what, address)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("%s %q 里端口不对", what, address)
	}
	return nil
}
