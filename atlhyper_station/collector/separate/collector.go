// Package separate 在主要的采集器之外另跑一份，设置换了就只重起它，主要那一份不知道。
// 它起不来、停不下来都不影响别的数据：隔一会儿再起，停不下来就等着。
package separate

import (
	"bytes"
	"context"
	"errors"
	"time"

	"AtlHyper/common/logger"
)

var log = logger.Module("Station")

const (
	// lookEvery 多久看一次设置换没换：读几个小文件，不费什么
	lookEvery = 5 * time.Second
	// firstRetry、lastRetry 起不来、自己退出之后隔多久再起：一次比一次久
	firstRetry = 10 * time.Second
	lastRetry  = time.Minute
	// steadyAfter 跑了这么久再退出的，重新从 firstRetry 算
	steadyAfter = 5 * time.Minute
	// slowStop 停了这么久还没有停完就说一声
	slowStop = time.Minute
)

// Collector 另跑的那一份
type Collector struct {
	Name string
	// Ready 可以起了没有；没有给就是一来就能起
	Ready func() bool
	// Config 现在该用的设置，每隔一会儿问一次；读不全时给错误，先照旧。⛔ 里面有密码，只比一不一样，不打印
	Config func() ([]byte, error)
	// Start 照设置跑，到 ctx 取消、手里的写完，或自己出错才返回
	Start func(ctx context.Context, config []byte) error

	every, retry time.Duration // 测试里改短；不写用上面的
}

// running 正在跑的一份
type running struct {
	config []byte
	since  time.Time
	stop   context.CancelFunc
	done   chan error
}

// Keep 一直照着现在的设置跑，直到 ctx 取消、手里的停好
func (c Collector) Keep(ctx context.Context) {
	every, first := c.every, c.retry
	if every == 0 {
		every = lookEvery
	}
	if first == 0 {
		first = firstRetry
	}
	var now *running
	var notBefore time.Time
	var said string
	var last []byte // 上一次起的时候用的；换了设置就不用等满再起
	wait := first
	for c.Ready != nil && !c.Ready() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
	for {
		config, err := c.Config()
		if err != nil {
			if err.Error() != said { // 一直读不全的只说一次
				said = err.Error()
				log.Warn("这一份采集器的设置没有读全，先照旧", "collector", c.Name, "err", err)
			}
		} else {
			said = ""
		}
		usable := err == nil || last == nil && config != nil
		if usable && now != nil && !bytes.Equal(config, now.config) {
			log.Info("设置换了，只重起这一份采集器", "collector", c.Name)
			c.halt(now)
			now, wait, notBefore = nil, first, time.Time{}
		}
		if usable && now == nil && (time.Now().After(notBefore) || !bytes.Equal(config, last)) {
			now, last = c.launch(config), config
		}
		var ended chan error
		if now != nil {
			ended = now.done
		}
		select {
		case <-ctx.Done():
			if now != nil {
				c.halt(now)
			}
			return
		case err := <-ended:
			if err == nil {
				err = errExited
			}
			if time.Since(now.since) > steadyAfter {
				wait = first
			}
			log.Warn("这一份采集器停了，隔一会儿再起", "collector", c.Name, "in", wait, "err", err)
			now.stop()
			now, notBefore = nil, time.Now().Add(wait)
			wait = min(2*wait, lastRetry)
		case <-time.After(every):
		}
	}
}

var errExited = errors.New("自己退出了，原因在上面它的日志里")

func (c Collector) launch(config []byte) *running {
	ctx, stop := context.WithCancel(context.Background())
	one := &running{config: config, since: time.Now(), stop: stop, done: make(chan error, 1)}
	go func() { one.done <- c.Start(ctx, config) }()
	return one
}

// halt 停下、等它停完：没有停完就起下一份，两份会抢同一个口
func (c Collector) halt(one *running) {
	one.stop()
	select {
	case <-one.done:
		return
	case <-time.After(slowStop):
	}
	log.Warn("这一份采集器还没有停下来，等它停完再起；别的数据不受影响", "collector", c.Name)
	<-one.done
}
