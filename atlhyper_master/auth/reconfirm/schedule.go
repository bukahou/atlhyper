// Package reconfirm 用外部账号登录的人，隔几天要回那边确认一次：在那边被停掉的人，本系统不会知道，靠这个让他进不来。
//
// 网页登录的续期（auth/session）与外部程序的续期（auth/programaccess）问的是同一份 Schedule。
package reconfirm

import (
	"strings"
	"time"
)

// Schedule 现在开着哪几家外部登录、各隔多久要确认一次；nil = 不管这件事
type Schedule struct{ every map[string]time.Duration }

// NewSchedule every 是上游名 → 隔多久（0 = 这一家不要）；空的 = 外部登录关着
func NewSchedule(every map[string]time.Duration) *Schedule { return &Schedule{every: every} }

// Due 经 upstream 登录、最近一次在那边确认是在 at 的人，现在该不该回去再确认一次。照现在的配置算：天数改小了，已有的登录跟着变。
//
//   - 那一家已经不在配置里（去掉了，或改了名）：该。没有谁再能替他确认
//   - 不知道是哪一家（升级前的登录没有记）：开着的几家里有一家该，就该
//   - 不知道什么时候确认的（at 为零值）：那一家要确认的话，该
func (s *Schedule) Due(upstream string, at, now time.Time) bool {
	if s == nil {
		return false
	}
	if every, open := s.every[upstream]; open {
		return passed(every, at, now)
	}
	if len(s.every) == 0 || recorded(upstream) {
		return true
	}
	for _, every := range s.every {
		if passed(every, at, now) {
			return true
		}
	}
	return false
}

// SignInWith 该确认的人要去哪一家；那一家不在了、说不准是哪一家时为空
func (s *Schedule) SignInWith(upstream string) string {
	if s == nil {
		return ""
	}
	if _, open := s.every[upstream]; open {
		return upstream
	}
	if len(s.every) == 1 && !recorded(upstream) {
		for only := range s.every {
			return only
		}
	}
	return ""
}

func passed(every time.Duration, at, now time.Time) bool {
	return every > 0 && !now.Before(at.Add(every))
}

// recorded 记着的是不是一个上游名。更早的版本没有记，升级时填的是签发方的主机名：上游名里不会有点与冒号
func recorded(upstream string) bool { return upstream != "" && !strings.ContainsAny(upstream, ".:") }
