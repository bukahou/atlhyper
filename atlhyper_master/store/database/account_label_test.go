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

// 要登录才看得到的地方：没有名字、也没有账号名的写邮箱；别的与外面的写法一样
func TestUserLabelInside(t *testing.T) {
	for want, u := range map[string]*User{
		"alice@example.com":         {ID: 12, Kind: UserKindLocal, Email: "alice@example.com"},
		"#12":                       {ID: 12, Kind: UserKindLocal},
		"bob":                       {ID: 12, Kind: UserKindLocal, Username: "bob", Email: "bob@example.com"},
		"Carol (google)":            {ID: 12, Kind: UserKindSocial, DisplayName: "Carol", Upstream: "google", Email: "carol@example.com"},
		"dana@example.com (google)": {ID: 12, Kind: UserKindSocial, DisplayName: " \u200b", Upstream: "google", Email: "dana@example.com"},
		"#12 (google)":              {ID: 12, Kind: UserKindSocial, Upstream: "google"},
	} {
		if got := u.LabelInside(); got != want {
			t.Errorf("%q，应为 %q", got, want)
		}
		if got := u.FriendlyLabelInside(); got != want {
			t.Errorf("给人看的：%q，应为 %q", got, want)
		}
	}
	named := &User{ID: 12, Kind: UserKindLocal, DisplayName: "Erin", Email: "erin@example.com"}
	if named.LabelInside() != "Erin (#12)" || named.FriendlyLabelInside() != "Erin" {
		t.Errorf("填过名字的：%q %q", named.LabelInside(), named.FriendlyLabelInside())
	}
}

// 自己起的名字不许写得像另一个账号
func TestNameReserved(t *testing.T) {
	for name, want := range map[string]bool{
		"Alice (google)": true, "Alice (#3)": true, "Alice（ops）": true, "Alice(ops)": true, "()": true, "#3": true, "boss@example.com": true, "AtlHyper": true,
		"Alice": false, "陈一": false, "Alice (she) Lin": false, "#3 on call": false, "C#": false, "at-lhyper": false,
	} {
		if NameReserved(name) != want {
			t.Errorf("%q 应为 %v", name, want)
		}
	}
}

// 名字就是一个邮箱的（有的登录服务把邮箱当名字给）、写得像编号的，当成没有名字：外面写自己的编号，里面写自己的邮箱
func TestUserLabel_NameThatIsNotAName(t *testing.T) {
	for name, display := range map[string]string{"自己的邮箱": "dana@example.com", "大小写不同": "Dana@Example.com", "另一个邮箱": "d.lee@corp.example", "别人的编号": "#1"} {
		u := &User{ID: 12, Kind: UserKindSocial, DisplayName: display, Upstream: "google", Email: "dana@example.com"}
		if u.Label() != "#12 (google)" || u.FriendlyLabel() != "#12 (google)" || u.LabelInside() != "dana@example.com (google)" {
			t.Errorf("%s：外面 %q、里面 %q", name, u.Label(), u.LabelInside())
		}
	}
	old := &User{ID: 12, Kind: UserKindSocial, Username: "dana@example.com", Upstream: "google", Email: "dana@example.com"}
	if old.Label() != "#12 (google)" {
		t.Errorf("以前建的、用户名就是邮箱的：%q", old.Label())
	}
	local := &User{ID: 12, Kind: UserKindLocal, DisplayName: "dana@example.com", Email: "dana@example.com"}
	if local.Label() != "#12" || local.FriendlyLabel() != "#12" || local.LabelInside() != "dana@example.com" {
		t.Errorf("本地账号：%q %q %q", local.Label(), local.FriendlyLabel(), local.LabelInside())
	}
	if at := (&User{ID: 12, Kind: UserKindSocial, DisplayName: "Dana @ Ops", Upstream: "google"}).Label(); at != "Dana @ Ops (google)" {
		t.Errorf("名字里只是有个 @：%q", at)
	}
}

// 记进库里的编号认得回是谁；别的写法不是编号
func TestNumberedLabel(t *testing.T) {
	for _, u := range []*User{{ID: 12, Kind: UserKindLocal, Email: "a@example.com"}, {ID: 7, Kind: UserKindSocial, Upstream: "google"}, {ID: 7, Kind: UserKindSocial}} {
		if id, ok := NumberedLabel(u.Label()); !ok || id != u.ID {
			t.Errorf("%q：得 %d %v", u.Label(), id, ok)
		}
	}
	for _, label := range []string{"", "alice", "Alice (#12)", "Alice (google)", "atlhyper", "#", "#12 on call", "#12 (a) (b)", "#99999999999999999999"} {
		if id, ok := NumberedLabel(label); ok {
			t.Errorf("%q 不是编号，得 %d", label, id)
		}
	}
}
