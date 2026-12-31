package replace

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// Mac 上由 launchd 管的那个服务，与它用的用户（安装脚本里只在 Mac 上用的那一段：atlhyper_master_v2/machines/install-mac.sh，由测试核对）
const (
	AgentJob     = "atlhyper-machine-agent"
	AgentMacUser = "_atlhyper"
)

const (
	// stopWithin 停下时送完手里那一批最多等多久，再不退出就强行停掉。它自己一分钟也会放弃
	stopWithin = 90 * time.Second
	stopLook   = 200 * time.Millisecond
)

// launchdService 停、起都经 launchctl。现在怎样 ⛔ 不从 launchctl print 里找：官方写明那不是接口。
// 停下没有，看原来那个进程还在不在；起来以后又退出没有，看 kickstart -p 说的那个进程还在不在
type launchdService struct {
	job, user string
	command   func(ctx context.Context, name string, args ...string) (string, error)
	alive     func(pid int) bool
	within    time.Duration
	started   int // 上一次重启以后是哪个进程；不知道为 0
}

func newLaunchdService() *launchdService {
	return &launchdService{job: AgentJob, user: AgentMacUser, command: output, alive: alive, within: stopWithin}
}

func alive(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func (s *launchdService) target() string { return "system/" + s.job }

func (s *launchdService) Restart(ctx context.Context) error {
	s.started = 0
	old := s.running(ctx)
	if len(old) > 0 {
		if _, err := s.launchctl(ctx, "kill", "SIGTERM", s.target()); err != nil {
			return err
		}
		if !s.gone(ctx, old) {
			log.Warn("平时跑着的那个一直没有停下来，强行停掉", "waited", s.within)
			if _, err := s.launchctl(ctx, "kill", "SIGKILL", s.target()); err != nil {
				return err
			}
			s.gone(ctx, old)
		}
	}
	// 停下以后 launchd 自己会再起（KeepAlive），这里问它起来的是哪一个，还没有起的当场起。
	// 问不到不算没有起来：不知道是哪个进程时，成不成只看时限内新的有没有证明自己
	said, err := s.launchctl(ctx, "kickstart", "-p", s.target())
	if s.started = onlyNumber(said); s.started == 0 {
		log.Warn("不知道起来的是哪个进程", "said", said, "err", err)
	}
	return ctx.Err()
}

func (s *launchdService) Exited(context.Context) (bool, error) {
	return s.started != 0 && !s.alive(s.started), nil
}

// running 平时跑着的那个：由 launchd 直接起的、那个用户的这个程序。它起的别的命令不算，系统替每个用户起的（distnoted 之类）也不算：那些不会跟着退出
func (s *launchdService) running(ctx context.Context) []int {
	said, _ := s.command(ctx, "/usr/bin/pgrep", "-P", "1", "-u", s.user, "-x", "atlhyper-agent") // 一个都没有时也算出错
	var pids []int
	for _, field := range strings.Fields(said) {
		if pid, err := strconv.Atoi(field); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// gone 等这几个都退出；等不到为假
func (s *launchdService) gone(ctx context.Context, pids []int) bool {
	for deadline := time.Now().Add(s.within); slices.ContainsFunc(pids, s.alive); {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return false
		}
		time.Sleep(stopLook)
	}
	return true
}

func (s *launchdService) launchctl(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return s.command(ctx, "/bin/launchctl", args...)
}

// onlyNumber 里面只有一个数时是它，不然为 0
func onlyNumber(text string) int {
	numbers := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsDigit(r) })
	if len(numbers) != 1 {
		return 0
	}
	n, _ := strconv.Atoi(numbers[0])
	return n
}
