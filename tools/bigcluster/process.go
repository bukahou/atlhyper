package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// clockTicks /proc 里 CPU 时间的单位（Linux 上固定每秒 100）
const clockTicks = 100

// child 起的一个进程与它占用的内存、CPU
type child struct {
	name string
	cmd  *exec.Cmd
	log  *os.File
	done chan error

	mu      sync.Mutex
	samples []int64 // 常驻内存里匿名的部分（容器内存上限主要按它算），字节
}

// startChild 用给定的环境变量起一份自己，⛔ 不继承现在的环境（里面可能有真集群的 KUBECONFIG 与 ClickHouse 地址）
func startChild(name, logPath string, env []string, limit limits) (*child, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	out, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	command := []string{self, name}
	if limit.hardMB > 0 || limit.cpus > 0 {
		// 放进一个临时的 systemd scope 里，由内核按 cgroup 限（与容器的上限是同一套）；进程号不变
		scope := []string{"systemd-run", "--user", "--scope", "--quiet"}
		if limit.hardMB > 0 {
			scope = append(scope, "-p", fmt.Sprintf("MemoryMax=%dM", limit.hardMB), "-p", "MemorySwapMax=0")
		}
		if limit.cpus > 0 {
			scope = append(scope, "-p", fmt.Sprintf("CPUQuota=%.0f%%", limit.cpus*100))
		}
		command = append(append(scope, "--"), command...)
		env = append(env, "PATH="+os.Getenv("PATH"), "XDG_RUNTIME_DIR="+os.Getenv("XDG_RUNTIME_DIR"), "DBUS_SESSION_BUS_ADDRESS="+os.Getenv("DBUS_SESSION_BUS_ADDRESS"))
	}
	if limit.goMB > 0 {
		env = append(env, fmt.Sprintf("GOMEMLIMIT=%dMiB", limit.goMB))
	}
	c := &child{name: name, cmd: exec.Command(command[0], command[1:]...), log: out, done: make(chan error, 1)}
	c.cmd.Env, c.cmd.Stdout, c.cmd.Stderr = env, out, out
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} // 自己没了它也不留着
	if err := c.cmd.Start(); err != nil {
		return nil, err
	}
	go func() { c.done <- c.cmd.Wait() }()
	return c, nil
}

func (c *child) stop() {
	_ = c.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-c.done:
	case <-time.After(15 * time.Second):
		_ = c.cmd.Process.Kill()
		<-c.done
	}
	_ = c.log.Close()
}

// exited 进程已经退出时返回原因
func (c *child) exited() error {
	select {
	case err := <-c.done:
		c.done <- err
		return fmt.Errorf("%s 退出了（日志 %s）: %v", c.name, c.log.Name(), err)
	default:
		return nil
	}
}

// watch 每 100 毫秒记一次内存，到 stop 关闭为止
func (c *child) watch(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(100 * time.Millisecond):
			if v := c.anonymousMemory(); v > 0 {
				c.mu.Lock()
				c.samples = append(c.samples, v)
				c.mu.Unlock()
			}
		}
	}
}

func (c *child) anonymousMemory() int64 {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", c.cmd.Process.Pid))
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(raw)) {
		if rest, ok := strings.CutPrefix(line, "RssAnon:"); ok {
			kb, _ := strconv.ParseInt(strings.Fields(rest)[0], 10, 64)
			return kb << 10
		}
	}
	return 0
}

// takeMemory 到现在为止的峰值与平均；之后从头记
func (c *child) takeMemory() (peak, average int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.samples {
		peak = max(peak, v)
		average += v
	}
	if len(c.samples) > 0 {
		average /= int64(len(c.samples))
	}
	c.samples = nil
	return peak, average
}

// cpuTime 用掉的 CPU 时间
func (c *child) cpuTime() time.Duration {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", c.cmd.Process.Pid))
	if err != nil {
		return 0
	}
	// 第二项是带括号的程序名（可能有空格），从右括号之后数：utime、stime 是第 14、15 项
	f := strings.Fields(string(raw[strings.LastIndexByte(string(raw), ')')+1:]))
	user, _ := strconv.ParseInt(f[11], 10, 64)
	system, _ := strconv.ParseInt(f[12], 10, 64)
	return time.Duration(user+system) * time.Second / clockTicks
}
