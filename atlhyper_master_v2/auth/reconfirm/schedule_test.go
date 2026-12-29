package reconfirm

import (
	"testing"
	"time"
)

const day = 24 * time.Hour

var now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

// 该不该回那边再确认一次
func TestDue(t *testing.T) {
	never := NewSchedule(map[string]time.Duration{"google": 0})
	mixed := NewSchedule(map[string]time.Duration{"google": 0, "corp": 7 * day})
	off := NewSchedule(nil)
	for _, c := range []struct {
		label    string
		schedule *Schedule
		upstream string
		at       time.Time
		want     bool
	}{
		{"还没到", mixed, "corp", ago(7*day - time.Second), false},
		{"正好到了", mixed, "corp", ago(7 * day), true},
		{"另一家要确认，与这一家无关", mixed, "google", ago(400 * day), false},
		{"要确认，而不知道上次是什么时候", mixed, "corp", time.Time{}, true},
		{"不用确认，不知道也不要紧", mixed, "google", time.Time{}, false},

		{"那一家已经不在配置里", mixed, "gone", ago(time.Minute), true},
		{"那一家不在了，剩下的一家不用确认", never, "gone", ago(time.Minute), true},
		{"外部登录整个关了", off, "google", ago(time.Minute), true},

		{"没记是哪一家，都不用确认", never, "", time.Time{}, false},
		{"没记是哪一家，按最严的算：还没到", mixed, "", ago(day), false},
		{"没记是哪一家，按最严的算：到了", mixed, "", ago(8 * day), true},
		{"以前的版本记的主机名，同样不知道是哪一家", never, "accounts.google.com", ago(400 * day), false},
		{"主机名带端口", never, "localhost:8080", ago(400 * day), false},
		{"没记是哪一家，外部登录关了", off, "", ago(time.Minute), true},

		{"没有这份安排：不管这件事", nil, "gone", time.Time{}, false},
	} {
		if got := c.schedule.Due(c.upstream, c.at, now); got != c.want {
			t.Errorf("%s：%v，want %v", c.label, got, c.want)
		}
	}
}

// 重新登录时说得出是哪一家的才说
func TestSignInWith(t *testing.T) {
	one := NewSchedule(map[string]time.Duration{"google": 0})
	two := NewSchedule(map[string]time.Duration{"google": 0, "corp": 7 * day})
	for _, c := range []struct {
		schedule       *Schedule
		upstream, want string
	}{
		{two, "corp", "corp"}, {two, "", ""}, {two, "gone", ""}, {two, "accounts.google.com", ""},
		{one, "", "google"}, {one, "accounts.google.com", "google"}, {one, "gone", ""}, {NewSchedule(nil), "google", ""}, {nil, "google", ""},
	} {
		if got := c.schedule.SignInWith(c.upstream); got != c.want {
			t.Errorf("开着 %+v 时 %q → %q，want %q", c.schedule, c.upstream, got, c.want)
		}
	}
}
