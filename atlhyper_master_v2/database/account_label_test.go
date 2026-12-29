package database

import "testing"

func TestUserLabel(t *testing.T) {
	social := func(display, username, upstream string) *User {
		return &User{ID: 12, Kind: UserKindSocial, DisplayName: display, Username: username, Upstream: upstream, Email: "alice@example.com"}
	}
	for label, c := range map[string]struct {
		user            *User
		label, friendly string
	}{
		"本地账号":         {&User{ID: 1, Kind: UserKindLocal, Username: "alice", DisplayName: "Alice"}, "alice", "Alice"},
		"没有显示名的本地账号":   {&User{ID: 1, Kind: UserKindLocal, Username: "alice"}, "alice", "alice"},
		"没有账号名、填过名字":   {&User{ID: 12, Kind: UserKindLocal, DisplayName: "admin", Email: "alice@example.com"}, "admin (#12)", "admin"},
		"没有账号名、没填名字":   {&User{ID: 12, Kind: UserKindLocal, Email: "alice@example.com"}, "#12", "#12"},
		"名字全是看不见的本地账号": {&User{ID: 12, Kind: UserKindLocal, DisplayName: " \u200b", Email: "alice@example.com"}, "#12", "#12"},
		"服务账号":         {&User{ID: 2, Kind: UserKindService, Username: "ci-bot", DisplayName: "CI"}, "ci-bot", "CI"},
		"第三方账号":        {social("Alice", "", "google"), "Alice (google)", "Alice (google)"},
		"名字叫 admin 的":  {social("admin", "", "google"), "admin (google)", "admin (google)"},
		"没有名字":         {social("", "", "google"), "#12 (google)", "#12 (google)"},
		"名字全是看不见的":     {social(" \u200b\u2060\t", "", "google"), "#12 (google)", "#12 (google)"},
		"名字里有改变书写方向的":  {social("admin\u202e", "", "google"), "admin (google)", "admin (google)"},
		"表情照旧":         {social("👩\u200d💻 Kim", "", "google"), "👩\u200d💻 Kim (google)", "👩\u200d💻 Kim (google)"},
		"以前建的有用户名":     {social("", "bob", "id.example.com"), "bob (id.example.com)", "bob (id.example.com)"},
		"不知道哪个上游":      {social("Alice", "", ""), "Alice (external)", "Alice (external)"},
	} {
		if got := c.user.Label(); got != c.label {
			t.Errorf("%s：Label = %q，want %q", label, got, c.label)
		}
		if got := c.user.FriendlyLabel(); got != c.friendly {
			t.Errorf("%s：FriendlyLabel = %q，want %q", label, got, c.friendly)
		}
	}
}

// 管理员对名单上的人做了什么：只有编号的写邮箱，别的同 Label
func TestUserManagedLabel(t *testing.T) {
	for want, u := range map[string]*User{
		"alice@example.com": {ID: 12, Kind: UserKindLocal, Email: "alice@example.com"},
		"#12":               {ID: 12, Kind: UserKindLocal},
		"bob":               {ID: 12, Kind: UserKindLocal, Username: "bob", Email: "bob@example.com"},
		"Carol (google)":    {ID: 12, Kind: UserKindSocial, DisplayName: "Carol", Upstream: "google", Email: "carol@example.com"},
	} {
		if got := u.ManagedLabel(); got != want {
			t.Errorf("%q，应为 %q", got, want)
		}
	}
}
