package outside

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/collector/otelcol"

	"AtlHyper/atlhyper_agent/embedded"
	"AtlHyper/common/embeddedcollector"
)

const (
	// firstRetry、lastRetry 一块起不来、自己退出之后隔多久再起：一次比一次久
	firstRetry = 10 * time.Second
	lastRetry  = time.Minute
	// steadyAfter 跑了这么久再退出的，重新从 firstRetry 算
	steadyAfter = 5 * time.Minute
	// stopWithin 停一块最多等多久：手里那一批最多要等主控 40 秒
	stopWithin = time.Minute
)

// errStuck 一块停不下来：它占着的文件与口都没有放，这个进程里再起不了它。退出，由 systemd 整个重来
var errStuck = errors.New("采集器停不下来")

// wanted 要跑成什么样
type wanted struct {
	config []byte   // nil = 停着
	forget []string // 停着的时候要删掉的文件：不再收的那一样，读到哪了、没有送完的都不留
	fresh  []string // 刚点名的几个日志文件：多了就停一下，做完 begin 再起
	begin  func()   // 停着的时候做：fresh 里的从现在起读
}

func (w wanted) same(other wanted) bool {
	return bytes.Equal(w.config, other.config) && (w.config == nil) == (other.config == nil) && slices.Equal(w.forget, other.forget)
}

// part 一块：自己一个采集器，自己起停。坏了隔一会儿再起，别的几块不知道
type part struct {
	name  string
	stuck func(error) // 停不下来时叫

	mu        sync.Mutex
	want      wanted
	changed   chan struct{}
	collector *otelcol.Collector // 现在的那一个；没有在跑为 nil
	failed    error              // 上一次为什么停了；跑起来之后清掉
}

func newPart(name string, stuck func(error)) *part {
	return &part{name: name, stuck: stuck, changed: make(chan struct{}, 1)}
}

// set 换成要的样子；与现在要的一样时什么都不做
func (p *part) set(w wanted) {
	p.mu.Lock()
	defer p.mu.Unlock()
	same := p.want.same(w) && (len(w.fresh) == 0 || slices.Equal(p.want.fresh, w.fresh))
	p.want = w
	if same {
		return
	}
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

func (p *part) wantedNow() wanted {
	p.mu.Lock()
	defer p.mu.Unlock()
	select { // 接下来就照它做，前面的通知不用再理
	case <-p.changed:
	default:
	}
	return p.want
}

// partState 一块现在怎样
type partState int

const (
	partOff      partState = iota // 不用跑
	partStarting                  // 正在起
	partRunning
	partFailed // 起不来，隔一会儿再试
)

func (p *part) state() partState {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.want.config == nil:
		return partOff
	case p.collector != nil && p.collector.GetState() == otelcol.StateRunning:
		return partRunning
	case p.failed != nil:
		return partFailed
	default:
		return partStarting
	}
}

func (p *part) note(collector *otelcol.Collector, failed error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.collector, p.failed = collector, failed
}

// keep 一直照着要的样子跑，直到 ctx 取消、手里的停好
func (p *part) keep(ctx context.Context) {
	retry := firstRetry
	for ctx.Err() == nil {
		want := p.wantedNow()
		if want.config == nil {
			p.note(nil, nil)
			p.forget(want.forget)
			select {
			case <-ctx.Done():
			case <-p.changed:
			}
			continue
		}
		p.forget(want.forget)
		if want.begin != nil {
			want.begin()
		}
		began := time.Now()
		err, asked := p.runOnce(ctx, want.config)
		if errors.Is(err, errStuck) {
			p.stuck(err)
			return
		}
		if asked { // 要换成别的样子，或整个要停了
			retry = firstRetry
			continue
		}
		if time.Since(began) > steadyAfter {
			retry = firstRetry
		}
		log.Warn("这一块停了，隔一会儿再起", "part", p.name, "in", retry, "err", err)
		p.note(nil, err)
		select {
		case <-ctx.Done():
		case <-p.changed:
		case <-time.After(retry):
		}
		retry = min(2*retry, lastRetry)
	}
}

var errExited = errors.New("采集器自己退出了，原因在上面它的日志里")

// runOnce 跑到要换样子、要停，或它自己退出；asked 为真 = 是我们要它停的
func (p *part) runOnce(ctx context.Context, config []byte) (err error, asked bool) {
	collector, err := embedded.Program.NewCollector(config, embeddedcollector.StopByCaller)
	if err != nil {
		return err, false
	}
	running, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	done := make(chan error, 1)
	go func() { done <- collector.Run(running) }()
	p.note(collector, nil)
	defer func() { p.note(nil, nil) }()
	select {
	case err := <-done:
		if err == nil {
			err = errExited
		}
		return err, false
	case <-ctx.Done():
	case <-p.changed:
	}
	stop()
	select {
	case <-done:
		return nil, true
	case <-time.After(stopWithin):
		return errStuck, true
	}
}

// forget 删掉不再收的那几样留下的文件。只在没有采集器开着它们的时候
func (p *part) forget(patterns []string) {
	for _, pattern := range patterns {
		files, _ := filepath.Glob(pattern)
		for _, file := range files {
			if err := os.Remove(file); err != nil {
				log.Warn("不再收的东西没有删掉", "part", p.name, "file", file, "err", err)
			}
		}
	}
}
