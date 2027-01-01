// periodic.go 定时跑一轮的后台协程：几个来源的起停都用它。

package source

import (
	"sync"
	"time"
)

// periodicRun 定时跑一轮。零值可用，嵌进来源里；停掉之后可以再起
type periodicRun struct {
	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	done    chan struct{}
}

// start 立即跑一次 check，之后每隔 interval 跑一次；已经在跑时不再起，返回 false
func (p *periodicRun) start(interval time.Duration, check func()) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		return false
	}
	p.running = true
	p.stopCh, p.done = make(chan struct{}), make(chan struct{})
	go runPeriodically(interval, p.stopCh, p.done, check)
	return true
}

// Stop 停止检测协程并等它退出。重复调用无效果
func (p *periodicRun) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running {
		return nil
	}
	p.running = false
	close(p.stopCh)
	<-p.done
	return nil
}

// runPeriodically 立即跑一次，之后按间隔跑，直到 stopCh 关闭；退出时关闭 done
func runPeriodically(interval time.Duration, stopCh <-chan struct{}, done chan<- struct{}, run func()) {
	defer close(done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	run()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			run()
		}
	}
}
